package p2p_utxo

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
	"github.com/docufank/docufank.chain/internal/utxomempool"
)

const (
	NetworkID          = "docufank-utxo-v2-mainnet"
	ProtocolVersion    = 2
	MinProtocolVersion = 2
	MaxMessageSize     = 8 << 20
	MaxBlockBatch      = 32
	MaxPeers           = 64
	MaxSyncBlocks      = 100000
	MaxSyncBytes       = 256 << 20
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

type BlockPayload struct {
	Block utxoblock.BlockV2 `json:"block"`
}

type peer struct {
	conn         net.Conn
	writeMu      sync.Mutex
	mu           sync.Mutex
	versionSeen  bool
	ackSeen      bool
	remoteHeight uint64
	remoteTip    string
	syncActive   bool
	syncBlocks   []utxoblock.BlockV2
	syncBytes    int64
}

type Node struct {
	mu               sync.RWMutex
	db               *storage.DatabaseV2
	path             string
	rule             storage.DifficultyRuleV2
	mempool          *utxomempool.Mempool
	peersMu          sync.Mutex
	peers            map[string]*peer
	listener         net.Listener
	ctx              context.Context
	cancel           context.CancelFunc
	seedMu           sync.Mutex
	seeds            map[string]struct{}
	guard            *peerGuard
	tlsCert          tls.Certificate
	tlsRoots         *x509.CertPool
	tlsOn            bool
	peerPolicyMu     sync.RWMutex
	allowedPeerCerts map[string]struct{}
	revokedPeerCerts map[string]struct{}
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
		guard:   newPeerGuard(MaxPeers),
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
	if n.tlsOn {
		listener = tls.NewListener(listener, n.serverTLSConfig())
	} else if !isLoopbackListenAddress(address) {
		_ = listener.Close()
		n.peersMu.Unlock()
		return errors.New("refuse plaintext P2P on non-loopback address; configure mutual TLS first")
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
	conn, err := n.dialPeer(address)
	if err != nil {
		return err
	}
	go n.serveConn(conn)
	return nil
}

// EnableMutualTLS configures certificate-authenticated TLS 1.3 for inbound and
// outbound V2 P2P connections. The certificate must be signed by caFile, and
// every peer must present a certificate signed by the same trusted CA.
// Configure it before Listen, Connect, or AddSeed.
func (n *Node) EnableMutualTLS(certFile, keyFile, caFile string) error {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return fmt.Errorf("load P2P TLS key pair: %w", err)
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return fmt.Errorf("read P2P TLS CA: %w", err)
	}
	roots := x509.NewCertPool()
	if ok := roots.AppendCertsFromPEM(pem); !ok {
		return errors.New("P2P TLS CA file contains no valid certificates")
	}
	n.peersMu.Lock()
	defer n.peersMu.Unlock()
	if n.listener != nil || len(n.peers) != 0 {
		return errors.New("P2P mutual TLS must be configured before networking starts")
	}
	n.tlsCert = cert
	n.tlsRoots = roots
	n.tlsOn = true
	return nil
}

func (n *Node) serverTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion:       tls.VersionTLS13,
		Certificates:     []tls.Certificate{n.tlsCert},
		ClientAuth:       tls.RequireAndVerifyClientCert,
		ClientCAs:        n.tlsRoots,
		VerifyConnection: n.verifyPeerCertificate,
	}
}

func (n *Node) dialPeer(address string) (net.Conn, error) {
	if err := validatePeerAddress(address); err != nil {
		return nil, err
	}
	host, _, _ := net.SplitHostPort(address)
	n.peersMu.Lock()
	enabled := n.tlsOn
	cert := n.tlsCert
	roots := n.tlsRoots
	n.peersMu.Unlock()
	if !enabled {
		if !isLoopbackHost(host) {
			return nil, errors.New("refuse plaintext P2P connection to non-loopback peer; configure mutual TLS first")
		}
		return net.DialTimeout("tcp", address, HandshakeTimeout)
	}
	config := &tls.Config{
		MinVersion:       tls.VersionTLS13,
		Certificates:     []tls.Certificate{cert},
		RootCAs:          roots,
		ServerName:       host,
		VerifyConnection: n.verifyPeerCertificate,
	}
	dialer := &net.Dialer{Timeout: HandshakeTimeout}
	conn, err := tls.DialWithDialer(dialer, "tcp", address, config)
	if err != nil {
		return nil, fmt.Errorf("P2P mutual TLS handshake: %w", err)
	}
	return conn, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isLoopbackListenAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	return err == nil && isLoopbackHost(host)
}

// AddSeed registers a bootstrap peer and maintains a reconnect loop.
// The peer list is bounded and only accepts host:port TCP endpoints.
func (n *Node) AddSeed(address string) error {
	if err := validatePeerAddress(address); err != nil {
		return err
	}
	// Never dial this node's own advertised listening endpoint. A peer may
	// gossip a seed address back to the node that originally advertised it.
	n.peersMu.Lock()
	if n.listener != nil && n.listener.Addr().String() == address {
		n.peersMu.Unlock()
		return nil
	}
	n.peersMu.Unlock()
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
	if err != nil || host == "" || len(host) > 253 ||
		strings.TrimSpace(host) != host || strings.ContainsAny(host, " \t\r\n") ||
		len(portText) > 5 {
		return errors.New("peer address must contain a valid host:port")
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
		conn, err := n.dialPeer(address)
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
	// Only advertise explicitly configured bootstrap seeds. RemoteAddr on an
	// outbound TCP connection is the peer's ephemeral client port, not a
	// reliable listening endpoint; gossiping it creates self-connect loops.
	known := make(map[string]struct{})
	n.seedMu.Lock()
	for address := range n.seeds {
		known[address] = struct{}{}
	}
	n.seedMu.Unlock()

	addresses := make([]string, 0, len(known))
	for address := range known {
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
	host, _, splitErr := net.SplitHostPort(key)
	if splitErr != nil || n.guard.acquire(host) != nil {
		_ = conn.Close()
		return
	}
	p := &peer{conn: conn}

	n.peersMu.Lock()
	if len(n.peers) >= MaxPeers {
		n.peersMu.Unlock()
		n.guard.release(host)
		_ = conn.Close()
		return
	}
	if _, exists := n.peers[key]; exists {
		n.peersMu.Unlock()
		n.guard.release(host)
		_ = conn.Close()
		return
	}
	n.peers[key] = p
	n.peersMu.Unlock()

	defer func() {
		n.peersMu.Lock()
		delete(n.peers, key)
		n.peersMu.Unlock()
		n.guard.release(host)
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
		observation := n.guard.observeTraffic(host, len(scanner.Bytes()))
		if observation.Suspicious {
			// Two consecutive anomalous windows corroborate a rate spike.
			// recordFailure feeds the existing expiring quarantine policy.
			n.guard.recordFailure(host)
		}
		if !n.guard.allowMessage(host) {
			n.guard.recordFailure(host)
			return
		}
		var message Message
		if err := strictJSON(scanner.Bytes(), &message); err != nil || message.Type == "" || len(message.Payload) == 0 {
			n.guard.recordFailure(host)
			return
		}
		if !n.handleMessage(p, message) {
			n.guard.recordFailure(host)
			return
		}
	}
	if scanner.Err() != nil {
		n.guard.recordFailure(host)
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
		p.remoteTip = remote.Tip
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
		remoteTip := p.remoteTip
		p.mu.Unlock()
		n.mu.RLock()
		if n.db == nil || len(n.db.Blocks) == 0 {
			n.mu.RUnlock()
			return false
		}
		localGenesis := n.db.Blocks[0]
		localTip := n.db.Blocks[len(n.db.Blocks)-1].Hash
		n.mu.RUnlock()
		if err := n.send(p, "getpeers", struct {
			Limit uint32 `json:"limit"`
		}{Limit: 32}); err != nil {
			return false
		}
		if remoteTip == localTip {
			return true
		}
		p.mu.Lock()
		remoteHeight := p.remoteHeight
		p.mu.Unlock()
		checkpointPath := n.path + ".sync-checkpoint"
		var staged []utxoblock.BlockV2
		if checkpoint, checkpointErr := LoadSyncCheckpoint(checkpointPath); checkpointErr == nil &&
			checkpoint.RemoteHeight == remoteHeight && checkpoint.RemoteTip == remoteTip {
			staged = append([]utxoblock.BlockV2(nil), checkpoint.Blocks...)
		} else {
			_ = DeleteSyncCheckpoint(checkpointPath)
		}
		if len(staged) == 0 {
			staged = []utxoblock.BlockV2{localGenesis}
		}
		p.mu.Lock()
		p.syncActive = true
		p.syncBlocks = staged
		p.syncBytes = 0
		for _, block := range staged {
			encoded, _ := json.Marshal(block)
			p.syncBytes += int64(len(encoded))
		}
		nextHeight := uint64(len(staged))
		p.mu.Unlock()
		// Checkpoints are merely untrusted download hints. The complete chain
		// is always replay-validated before activation.
		return n.send(p, "getblocks", GetBlocksPayload{From: nextHeight}) == nil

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
		if !n.isReady(p) || strictJSON(message.Payload, &done) != nil || !done.Complete {
			return false
		}
		return n.completeSync(p)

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

	case "block":
		if !n.isReady(p) {
			return false
		}
		var incoming BlockPayload
		if strictJSON(message.Payload, &incoming) != nil {
			return false
		}
		return n.acceptBlock(p, incoming.Block) == nil

	case "blocks":
		if !n.isReady(p) {
			return false
		}
		var response BlocksPayload
		if strictJSON(message.Payload, &response) != nil ||
			len(response.Blocks) == 0 || len(response.Blocks) > MaxBlockBatch {
			return false
		}
		p.mu.Lock()
		if !p.syncActive || len(p.syncBlocks) == 0 ||
			len(p.syncBlocks)+len(response.Blocks) > MaxSyncBlocks ||
			p.syncBytes+int64(len(message.Payload)) > MaxSyncBytes {
			p.mu.Unlock()
			return false
		}
		candidateBlocks := append([]utxoblock.BlockV2(nil), p.syncBlocks...)
		for _, incoming := range response.Blocks {
			expectedHeight := uint64(len(candidateBlocks))
			previous := candidateBlocks[len(candidateBlocks)-1]
			if incoming.Height != expectedHeight || incoming.PreviousHash != previous.Hash {
				p.mu.Unlock()
				return false
			}
			candidateBlocks = append(candidateBlocks, incoming)
		}
		nextHeight := uint64(len(candidateBlocks))
		checkpoint := &SyncCheckpoint{
			Version: SyncCheckpointVersion, NetworkID: NetworkID,
			GenesisHash:  utxoblock.GenesisHashV2,
			RemoteHeight: p.remoteHeight, RemoteTip: p.remoteTip,
			NextHeight: nextHeight, Blocks: candidateBlocks,
		}
		if err := SaveSyncCheckpoint(n.path+".sync-checkpoint", checkpoint); err != nil {
			p.mu.Unlock()
			return false
		}
		p.syncBlocks = candidateBlocks
		p.syncBytes += int64(len(message.Payload))
		p.mu.Unlock()
		// Persist every accepted batch before requesting the next one.
		return n.send(p, "getblocks", GetBlocksPayload{From: nextHeight}) == nil
	default:
		return false
	}
}

func (n *Node) completeSync(p *peer) bool {
	p.mu.Lock()
	if !p.syncActive || len(p.syncBlocks) == 0 {
		p.mu.Unlock()
		return false
	}
	blocks := append([]utxoblock.BlockV2(nil), p.syncBlocks...)
	remoteHeight := p.remoteHeight
	remoteTip := p.remoteTip
	p.syncActive = false
	p.syncBlocks = nil
	p.syncBytes = 0
	p.mu.Unlock()

	if uint64(len(blocks)-1) != remoteHeight || blocks[len(blocks)-1].Hash != remoteTip {
		_ = DeleteSyncCheckpoint(n.path + ".sync-checkpoint")
		return false
	}
	candidate, err := storage.BuildDatabaseV2FromBlocks(blocks, n.rule)
	if err != nil {
		_ = DeleteSyncCheckpoint(n.path + ".sync-checkpoint")
		return false
	}
	candidateWork, err := CumulativeWork(candidate.Blocks)
	if err != nil {
		return false
	}

	n.mu.Lock()
	defer n.mu.Unlock()
	localWork, err := CumulativeWork(n.db.Blocks)
	if err != nil {
		return false
	}
	// Keep the active chain on equal work. Reorganizations require a
	// strictly greater fully validated cumulative-work candidate.
	if candidateWork.Cmp(localWork) <= 0 {
		_ = DeleteSyncCheckpoint(n.path + ".sync-checkpoint")
		return true
	}
	verifiedState, err := storage.ReplayV2(candidate, n.rule)
	if err != nil {
		return false
	}
	if err := storage.SaveV2(n.path, candidate); err != nil {
		return false
	}
	n.db = candidate
	// Chain activation is already durably committed. Checkpoint cleanup is
	// housekeeping: a failed unlink must not report sync failure or roll back
	// the now-active, fully replay-validated chain. A later handshake will
	// reject a checkpoint whose remote tip no longer matches.
	_ = DeleteSyncCheckpoint(n.path + ".sync-checkpoint")

	pending := n.mempool.Drain()
	for _, transaction := range pending {
		_ = n.mempool.Add(transaction, verifiedState.UTXO)
	}
	return true
}

func (n *Node) relayBlock(source *peer, block utxoblock.BlockV2) {
	n.peersMu.Lock()
	peers := make([]*peer, 0, len(n.peers))
	for _, candidate := range n.peers {
		if candidate != source && n.isReady(candidate) {
			peers = append(peers, candidate)
		}
	}
	n.peersMu.Unlock()
	for _, candidate := range peers {
		_ = n.send(candidate, "block", BlockPayload{Block: block})
	}
}

// acceptBlock validates a live block by replaying the entire candidate chain
// from the configured Genesis before it can become active.
func (n *Node) acceptBlock(source *peer, block utxoblock.BlockV2) error {
	n.mu.Lock()
	if n.db == nil || len(n.db.Blocks) == 0 {
		n.mu.Unlock()
		return errors.New("local chain is unavailable")
	}
	for _, known := range n.db.Blocks {
		if known.Hash == block.Hash {
			n.mu.Unlock()
			return nil
		}
	}
	tip := n.db.Blocks[len(n.db.Blocks)-1]
	if block.Height != tip.Height+1 || block.PreviousHash != tip.Hash {
		n.mu.Unlock()
		// A block on another branch is resolved through full-chain sync.
		return nil
	}
	blocks := append(append([]utxoblock.BlockV2(nil), n.db.Blocks...), block)
	candidate, err := storage.BuildDatabaseV2FromBlocks(blocks, n.rule)
	if err != nil {
		n.mu.Unlock()
		return fmt.Errorf("validate candidate block: %w", err)
	}
	oldWork, err := CumulativeWork(n.db.Blocks)
	if err != nil {
		n.mu.Unlock()
		return fmt.Errorf("calculate local cumulative work: %w", err)
	}
	newWork, err := CumulativeWork(candidate.Blocks)
	if err != nil {
		n.mu.Unlock()
		return fmt.Errorf("calculate candidate cumulative work: %w", err)
	}
	if newWork.Cmp(oldWork) <= 0 {
		n.mu.Unlock()
		return errors.New("candidate block does not increase cumulative work")
	}
	state, err := storage.ReplayV2(candidate, n.rule)
	if err != nil {
		n.mu.Unlock()
		return fmt.Errorf("replay candidate chain: %w", err)
	}
	if err := storage.SaveV2(n.path, candidate); err != nil {
		n.mu.Unlock()
		return fmt.Errorf("persist candidate chain: %w", err)
	}
	n.db = candidate
	n.mu.Unlock()

	pending := n.mempool.Drain()
	for _, transaction := range pending {
		_ = n.mempool.Add(transaction, state.UTXO)
	}
	n.relayBlock(source, block)
	return nil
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
