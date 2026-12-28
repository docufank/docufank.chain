package p2p_utxo

import (
	"bufio"
	"context"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
	"github.com/docufank/docufank.chain/internal/utxomempool"
)

const (
	NetworkID          = "docufank-utxo-v2-mainnet"
	ProtocolVersion    = 1
	MinProtocolVersion = 1
	MaxMessageSize     = 8 << 20
	MaxBlockBatch      = 32
	MaxPeers           = 64
	HandshakeTimeout   = 10 * time.Second
	PeerReadTimeout    = 2 * time.Minute
	PeerWriteTimeout   = 10 * time.Second
)

type Message struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

type VersionPayload struct {
	NetworkID          string `json:"network_id"`
	ProtocolVersion    uint32 `json:"protocol_version"`
	MinProtocolVersion uint32 `json:"min_protocol_version"`
	GenesisHash        string `json:"genesis_hash"`
	Height             uint64 `json:"height"`
	Tip                string `json:"tip"`
}

type GetBlocksPayload struct {
	From uint64 `json:"from"`
}

type BlocksPayload struct {
	Blocks []utxoblock.BlockV2 `json:"blocks"`
}

type peer struct {
	conn         net.Conn
	writeMu      sync.Mutex
	mu           sync.Mutex
	versionSeen  bool
	ackSeen      bool
	remoteHeight uint64
}

type Node struct {
	mu       sync.RWMutex
	db       *storage.DatabaseV2
	path     string
	rule     storage.DifficultyRuleV2
	mempool  *utxomempool.Mempool
	peersMu  sync.Mutex
	peers    map[string]*peer
	listener net.Listener
	ctx      context.Context
	cancel   context.CancelFunc
	seedMu   sync.Mutex
	seeds    map[string]struct{}
}

func NewNode(db *storage.DatabaseV2, databasePath string, rule storage.DifficultyRuleV2) (*Node, error) {
	if db == nil {
		return nil, errors.New("UTXO database is nil")
	}
	if databasePath == "" {
		return nil, errors.New("UTXO database path is empty")
	}
	if rule == nil && len(db.Blocks) > 1 {
		return nil, errors.New("consensus difficulty rule is required")
	}
	if _, err := storage.ReplayV2(db, rule); err != nil {
		return nil, fmt.Errorf("refuse to start node with unverified chain: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Node{
		db:      db,
		path:    databasePath,
		rule:    rule,
		peers:   make(map[string]*peer),
		mempool: utxomempool.New(),
		ctx:     ctx,
		cancel:  cancel,
		seeds:   make(map[string]struct{}),
	}, nil
}

func (n *Node) version() (VersionPayload, error) {
	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.db == nil || len(n.db.Blocks) == 0 {
		return VersionPayload{}, errors.New("local UTXO chain is empty")
	}
	tip := n.db.Blocks[len(n.db.Blocks)-1]
	return VersionPayload{
		NetworkID:          NetworkID,
		ProtocolVersion:    ProtocolVersion,
		MinProtocolVersion: MinProtocolVersion,
		GenesisHash:        n.db.GenesisHash,
		Height:             uint64(len(n.db.Blocks) - 1),
		Tip:                tip.Hash,
	}, nil
}

func (n *Node) Listen(address string) error {
	n.peersMu.Lock()
	if n.listener != nil {
		n.peersMu.Unlock()
		return errors.New("UTXO P2P listener already started")
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		n.peersMu.Unlock()
		return err
	}
	n.listener = listener
	n.peersMu.Unlock()

	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go n.serveConn(conn)
		}
	}()
	return nil
}

func (n *Node) Connect(address string) error {
	if err := validatePeerAddress(address); err != nil {
		return err
	}
	conn, err := net.DialTimeout("tcp", address, HandshakeTimeout)
	if err != nil {
		return err
	}
	go n.serveConn(conn)
	return nil
}

// AddSeed registers a bootstrap peer and maintains a reconnect loop.
// The peer list is bounded and only accepts host:port TCP endpoints.
func (n *Node) AddSeed(address string) error {
	if err := validatePeerAddress(address); err != nil {
		return err
	}
	n.seedMu.Lock()
	if _, exists := n.seeds[address]; exists {
		n.seedMu.Unlock()
		return nil
	}
	if len(n.seeds) >= 128 {
		n.seedMu.Unlock()
		return errors.New("maximum known peer addresses reached")
	}
	n.seeds[address] = struct{}{}
	n.seedMu.Unlock()
	go n.reconnectSeed(address)
	return nil
}

func validatePeerAddress(address string) error {
	host, portText, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return errors.New("peer address must be host:port")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return errors.New("peer address has invalid TCP port")
	}
	return nil
}

func (n *Node) reconnectSeed(address string) {
	backoff := time.Second
	for {
		select {
		case <-n.ctx.Done():
			return
		default:
		}
		conn, err := net.DialTimeout("tcp", address, HandshakeTimeout)
		if err == nil {
			backoff = time.Second
			n.serveConn(conn)
		}
		select {
		case <-n.ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
		}
	}
}

func (n *Node) peerAddressSnapshot() []string {
	n.seedMu.Lock()
	defer n.seedMu.Unlock()
	addresses := make([]string, 0, len(n.seeds))
	for address := range n.seeds {
		addresses = append(addresses, address)
	}
	sort.Strings(addresses)
	if len(addresses) > 32 {
		addresses = addresses[:32]
	}
	return addresses
}

func (n *Node) Close() error {
	if n.cancel != nil {
		n.cancel()
	}
	n.peersMu.Lock()
	if n.listener != nil {
		_ = n.listener.Close()
		n.listener = nil
	}
	peers := make([]*peer, 0, len(n.peers))
	for _, p := range n.peers {
		peers = append(peers, p)
	}
	n.peersMu.Unlock()
	for _, p := range peers {
		_ = p.conn.Close()
	}
	return nil
}

func (n *Node) serveConn(conn net.Conn) {
	key := conn.RemoteAddr().String()
	p := &peer{conn: conn}

	n.peersMu.Lock()
	if len(n.peers) >= MaxPeers {
		n.peersMu.Unlock()
		_ = conn.Close()
		return
	}
	if _, exists := n.peers[key]; exists {
		n.peersMu.Unlock()
		_ = conn.Close()
		return
	}
	n.peers[key] = p
	n.peersMu.Unlock()

	defer func() {
		n.peersMu.Lock()
		delete(n.peers, key)
		n.peersMu.Unlock()
		_ = conn.Close()
	}()

	_ = conn.SetDeadline(time.Now().Add(HandshakeTimeout))
	version, err := n.version()
	if err != nil {
		return
	}
	if err := n.send(p, "version", version); err != nil {
		return
	}

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 64*1024), MaxMessageSize)
	for scanner.Scan() {
		_ = conn.SetDeadline(time.Now().Add(PeerReadTimeout))
		var message Message
		if err := strictJSON(scanner.Bytes(), &message); err != nil || message.Type == "" || len(message.Payload) == 0 {
			return
		}
		if !n.handleMessage(p, message) {
			return
		}
	}
}

func strictJSON(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return errors.New("multiple JSON values")
		}
		return err
	}
	return nil
}

func (n *Node) send(p *peer, kind string, payload any) error {
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	data, err := json.Marshal(Message{Type: kind, Payload: payloadBytes})
	if err != nil {
		return err
	}
	if len(data) > MaxMessageSize {
		return errors.New("P2P message exceeds maximum size")
	}
	data = append(data, '\n')
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	_ = p.conn.SetWriteDeadline(time.Now().Add(PeerWriteTimeout))
	for len(data) > 0 {
		written, writeErr := p.conn.Write(data)
		if writeErr != nil {
			return writeErr
		}
		if written == 0 {
			return errors.New("peer connection closed during write")
		}
		data = data[written:]
	}
	return nil
}

func (n *Node) isReady(p *peer) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.versionSeen && p.ackSeen
}

func validateRemoteVersion(remote VersionPayload) error {
	if remote.NetworkID != NetworkID {
		return errors.New("peer belongs to another network")
	}
	if remote.GenesisHash != utxoblock.GenesisHashV2 {
		return errors.New("peer has a different genesis")
	}
	if remote.ProtocolVersion < MinProtocolVersion ||
		remote.MinProtocolVersion > ProtocolVersion ||
		remote.ProtocolVersion < remote.MinProtocolVersion ||
		remote.MinProtocolVersion == 0 {
		return errors.New("peer protocol versions are incompatible")
	}
	// Height zero is valid: a fresh node contains only Genesis.
	if remote.Tip == "" || len(remote.Tip) != 64 {
		return errors.New("peer tip hash is invalid")
	}
	return nil
}

// Mempool returns the node's thread-safe UTXO transaction pool.
func (n *Node) Mempool() *utxomempool.Mempool {
	return n.mempool
}

// BroadcastTransaction validates a transaction against the replayed local
// UTXO state, adds it to the mempool, and relays it to connected peers.
func (n *Node) BroadcastTransaction(transaction utxo.Transaction) error {
	n.mu.RLock()
	if n.db == nil {
		n.mu.RUnlock()
		return errors.New("local UTXO chain is unavailable")
	}
	state, err := storage.ReplayV2(n.db, n.rule)
	n.mu.RUnlock()
	if err != nil {
		return fmt.Errorf("replay local chain before mempool admission: %w", err)
	}
	if err := n.mempool.Add(transaction, state.UTXO); err != nil {
		return err
	}
	n.relayTransaction(nil, transaction)
	return nil
}

func (n *Node) relayTransaction(source *peer, transaction utxo.Transaction) {
	n.peersMu.Lock()
	peers := make([]*peer, 0, len(n.peers))
	for _, candidate := range n.peers {
		if candidate != source && n.isReady(candidate) {
			peers = append(peers, candidate)
		}
	}
	n.peersMu.Unlock()
	for _, candidate := range peers {
		_ = n.send(candidate, "tx", transaction)
	}
}

func (n *Node) handleMessage(p *peer, message Message) bool {
	switch message.Type {
	case "version":
		var remote VersionPayload
		if strictJSON(message.Payload, &remote) != nil {
			return false
		}
		if remote.NetworkID != NetworkID || remote.GenesisHash != utxoblock.GenesisHashV2 {
			return false
		}
		if err := validateRemoteVersion(remote); err != nil {
			return false
		}
		p.mu.Lock()
		if p.versionSeen {
			p.mu.Unlock()
			return false
		}
		p.versionSeen = true
		p.remoteHeight = remote.Height
		p.mu.Unlock()
		return n.send(p, "verack", map[string]bool{"accepted": true}) == nil

	case "verack":
		var ack struct {
			Accepted bool `json:"accepted"`
		}
		if strictJSON(message.Payload, &ack) != nil || !ack.Accepted {
			return false
		}
		p.mu.Lock()
		if !p.versionSeen || p.ackSeen {
			p.mu.Unlock()
			return false
		}
		p.ackSeen = true
		remoteHeight := p.remoteHeight
		p.mu.Unlock()
		n.mu.RLock()
		localHeight := uint64(len(n.db.Blocks) - 1)
		n.mu.RUnlock()
		if err := n.send(p, "getpeers", struct {
			Limit uint32 `json:"limit"`
		}{Limit: 32}); err != nil {
			return false
		}
		if remoteHeight > localHeight {
			// From is the height of the first block requested. Genesis (0)
			// is already present and must never be downloaded again.
			return n.send(p, "getblocks", GetBlocksPayload{From: localHeight + 1}) == nil
		}
		return true

	case "getblocks":
		if !n.isReady(p) {
			return false
		}
		var request GetBlocksPayload
		if strictJSON(message.Payload, &request) != nil {
			return false
		}
		n.mu.RLock()
		if request.From == uint64(len(n.db.Blocks)) {
			n.mu.RUnlock()
			return n.send(p, "syncdone", map[string]bool{"complete": true}) == nil
		}
		if request.From == 0 || request.From > uint64(len(n.db.Blocks)) {
			n.mu.RUnlock()
			return false
		}
		end := request.From + MaxBlockBatch
		if end > uint64(len(n.db.Blocks)) {
			end = uint64(len(n.db.Blocks))
		}
		blocks := append([]utxoblock.BlockV2(nil), n.db.Blocks[request.From:end]...)
		n.mu.RUnlock()
		return n.send(p, "blocks", BlocksPayload{Blocks: blocks}) == nil

	case "syncdone":
		var done struct {
			Complete bool `json:"complete"`
		}
		return n.isReady(p) && strictJSON(message.Payload, &done) == nil && done.Complete

	case "getpeers":
		if !n.isReady(p) {
			return false
		}
		var request struct {
			Limit uint32 `json:"limit"`
		}
		if strictJSON(message.Payload, &request) != nil {
			return false
		}
		return n.send(p, "peers", struct {
			Addresses []string `json:"addresses"`
		}{Addresses: n.peerAddressSnapshot()}) == nil

	case "peers":
		if !n.isReady(p) {
			return false
		}
		var response struct {
			Addresses []string `json:"addresses"`
		}
		if strictJSON(message.Payload, &response) != nil || len(response.Addresses) > 32 {
			return false
		}
		for _, address := range response.Addresses {
			if address == p.conn.RemoteAddr().String() {
				continue
			}
			_ = n.AddSeed(address)
		}
		return true

	case "tx":
		if !n.isReady(p) {
			return false
		}
		var transaction utxo.Transaction
		if strictJSON(message.Payload, &transaction) != nil {
			return false
		}
		txID, err := transaction.ID()
		if err != nil {
			return false
		}
		if n.mempool.Has(txID) {
			return true
		}
		n.mu.RLock()
		state, replayErr := storage.ReplayV2(n.db, n.rule)
		n.mu.RUnlock()
		if replayErr != nil {
			return false
		}
		if err := n.mempool.Add(transaction, state.UTXO); err != nil {
			return false
		}
		n.relayTransaction(p, transaction)
		return true

	case "blocks":
		if !n.isReady(p) {
			return false
		}
		var response BlocksPayload
		if strictJSON(message.Payload, &response) != nil ||
			len(response.Blocks) == 0 || len(response.Blocks) > MaxBlockBatch {
			return false
		}
		newHeight, err := n.applyBlocks(response.Blocks)
		if err != nil {
			return false
		}
		// Always ask for the next height. The remote responds with another
		// batch or syncdone, so short final batches cannot silently stall.
		return n.send(p, "getblocks", GetBlocksPayload{From: newHeight}) == nil
	default:
		return false
	}
}

func (n *Node) applyBlocks(blocks []utxoblock.BlockV2) (uint64, error) {
	if n.rule == nil {
		return 0, errors.New("consensus difficulty rule is required before accepting non-genesis blocks")
	}
	n.mu.Lock()
	defer n.mu.Unlock()

	if n.db == nil || len(n.db.Blocks) == 0 {
		return 0, errors.New("local chain is unavailable")
	}
	candidate := *n.db
	candidate.Blocks = append([]utxoblock.BlockV2(nil), n.db.Blocks...)

	state, err := storage.ReplayV2(n.db, n.rule)
	if err != nil {
		return 0, fmt.Errorf("local chain failed replay: %w", err)
	}

	for _, incoming := range blocks {
		if incoming.Height != uint64(len(candidate.Blocks)) {
			return 0, errors.New("incoming block is not the next expected height")
		}
		previous := candidate.Blocks[len(candidate.Blocks)-1]
		expectedDifficulty, err := n.rule(incoming.Height, previous)
		if err != nil {
			return 0, err
		}
		if err := utxoblock.ValidateBlockV2(
			&incoming, state, incoming.Height, previous.Hash, expectedDifficulty,
		); err != nil {
			return 0, fmt.Errorf("peer supplied invalid block %d: %w", incoming.Height, err)
		}
		candidate.Blocks = append(candidate.Blocks, incoming)
	}

	candidate.TotalIssued = state.TotalIssued
	candidate.TotalMiningIssued = state.TotalMiningIssued
	candidate.UTXOs = make([]storage.UTXOEntryV2, 0, state.UTXO.Len())
	for outpoint, output := range state.UTXO.Snapshot() {
		candidate.UTXOs = append(candidate.UTXOs, storage.UTXOEntryV2{OutPoint: outpoint, Output: output})
	}
	sort.Slice(candidate.UTXOs, func(i, j int) bool {
		if candidate.UTXOs[i].OutPoint.TxID != candidate.UTXOs[j].OutPoint.TxID {
			return candidate.UTXOs[i].OutPoint.TxID < candidate.UTXOs[j].OutPoint.TxID
		}
		return candidate.UTXOs[i].OutPoint.Index < candidate.UTXOs[j].OutPoint.Index
	})

	verifiedState, err := storage.ReplayV2(&candidate, n.rule)
	if err != nil {
		return 0, fmt.Errorf("candidate chain replay failed: %w", err)
	}
	if err := storage.SaveV2(n.path, &candidate); err != nil {
		return 0, fmt.Errorf("persist verified candidate chain: %w", err)
	}
	n.db = &candidate

	// A confirmed block may spend inputs used by pending transactions.
	// Re-admit each pending transaction against the new canonical UTXO set.
	pending := n.mempool.Drain()
	for _, transaction := range pending {
		_ = n.mempool.Add(transaction, verifiedState.UTXO)
	}
	return uint64(len(candidate.Blocks)), nil
}

func (n *Node) Height() uint64 {
	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.db == nil {
		return 0
	}
	return uint64(len(n.db.Blocks) - 1)
}

func (n *Node) Peers() int {
	n.peersMu.Lock()
	defer n.peersMu.Unlock()
	count := 0
	for _, p := range n.peers {
		if n.isReady(p) {
			count++
		}
	}
	return count
}
