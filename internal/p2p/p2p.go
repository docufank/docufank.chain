package p2p

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"github.com/docufank/docufank.chain/internal/block"
	"github.com/docufank/docufank.chain/internal/chain"
	"github.com/docufank/docufank.chain/internal/mempool"
	"github.com/docufank/docufank.chain/internal/state"
	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/tx"
)

const (
	NetworkID           = "docufank-mainnet"
	ProtocolVersion     = 2
	MinProtocolVersion  = 2
	MaxMessageSize      = 10 * 1024 * 1024
	MaxBlockBatch       = 100
	MaxInventoryEntries = 1000
	HandshakeTimeout    = 10 * time.Second
	ConnectionTimeout   = 2 * time.Minute
	WriteTimeout        = 10 * time.Second
)

type Message struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type VersionPayload struct {
	NetworkID          string `json:"network_id"`
	ProtocolVersion    int    `json:"protocol_version"`
	MinProtocolVersion int    `json:"min_protocol_version"`
	Height             int    `json:"height"`
	Tip                string `json:"tip"`
}

type BlocksPayload struct {
	Blocks []block.Block `json:"blocks"`
}

type InvPayload struct {
	Hashes []string `json:"hashes"`
}

type GetDataPayload struct {
	Hashes []string `json:"hashes"`
}

type TxPayload struct {
	Tx tx.Transaction `json:"tx"`
}

type GetBlocksPayload struct {
	From int `json:"from"`
}

type Node struct {
	mu          sync.Mutex
	Chain       *chain.Chain
	Mempool     *mempool.Mempool
	ChainFile   string
	MempoolFile string

	peerMu          sync.Mutex
	peers           map[string]net.Conn
	handshakes      map[string]bool
	versionReceived map[string]bool

	sendMu sync.Mutex
}

func NewNode(c *chain.Chain, m *mempool.Mempool, chainFile, mempoolFile string) *Node {
	return &Node{
		Chain:           c,
		Mempool:         m,
		ChainFile:       chainFile,
		MempoolFile:     mempoolFile,
		peers:           make(map[string]net.Conn),
		handshakes:      make(map[string]bool),
		versionReceived: make(map[string]bool),
	}
}

func (n *Node) buildStateLocked() *state.State {
	st := state.New()

	if n.Chain == nil {
		return st
	}

	if err := st.ApplyGenesisChecked(n.Chain.Alloc); err != nil {
		return st
	}

	for i := 1; i < len(n.Chain.Blocks); i++ {
		for _, transaction := range n.Chain.Blocks[i].Transactions {
			_ = st.ApplyTx(
				transaction.From,
				transaction.To,
				transaction.Amount,
				transaction.Nonce,
			)
		}
	}

	return st
}

func (n *Node) saveLocked() error {
	if n.Chain == nil || n.Mempool == nil {
		return fmt.Errorf("chain or mempool is nil")
	}

	if err := storage.Save(n.ChainFile, n.Chain); err != nil {
		return fmt.Errorf("save chain: %w", err)
	}

	data, err := json.MarshalIndent(n.Mempool, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal mempool: %w", err)
	}

	if err := os.WriteFile(n.MempoolFile, data, 0600); err != nil {
		return fmt.Errorf("save mempool: %w", err)
	}

	return nil
}

func (n *Node) Listen(addr string) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}

			go n.handleConn(conn)
		}
	}()

	return nil
}

func (n *Node) Connect(addr string) error {
	conn, err := net.DialTimeout("tcp", addr, HandshakeTimeout)
	if err != nil {
		return err
	}

	go n.handleConn(conn)

	return nil
}

func (n *Node) versionPayload() (VersionPayload, error) {
	n.mu.Lock()
	defer n.mu.Unlock()

	if n.Chain == nil || len(n.Chain.Blocks) == 0 {
		return VersionPayload{}, fmt.Errorf("local chain is empty")
	}

	tip := n.Chain.Blocks[len(n.Chain.Blocks)-1]

	return VersionPayload{
		NetworkID:          NetworkID,
		ProtocolVersion:    ProtocolVersion,
		MinProtocolVersion: MinProtocolVersion,
		Height:             len(n.Chain.Blocks),
		Tip:                tip.Hash,
	}, nil
}

func (n *Node) handleConn(conn net.Conn) {
	key := conn.RemoteAddr().String()

	n.peerMu.Lock()

	if _, exists := n.peers[key]; exists {
		n.peerMu.Unlock()
		_ = conn.Close()
		return
	}

	n.peers[key] = conn
	n.handshakes[key] = false
	n.versionReceived[key] = false

	n.peerMu.Unlock()

	defer func() {
		n.peerMu.Lock()

		delete(n.peers, key)
		delete(n.handshakes, key)
		delete(n.versionReceived, key)

		n.peerMu.Unlock()

		_ = conn.Close()
	}()

	_ = conn.SetDeadline(time.Now().Add(HandshakeTimeout))

	version, err := n.versionPayload()
	if err != nil {
		return
	}

	if err := n.send(conn, "version", version); err != nil {
		return
	}

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 64*1024), MaxMessageSize)

	for scanner.Scan() {
		_ = conn.SetDeadline(time.Now().Add(ConnectionTimeout))

		var msg Message

		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			fmt.Println("P2P: invalid JSON message:", err)
			return
		}

		if msg.Type == "" {
			return
		}

		if !n.handleMessage(conn, msg) {
			return
		}
	}

	if err := scanner.Err(); err != nil {
		fmt.Println("P2P: connection error:", err)
	}
}

func (n *Node) send(conn net.Conn, msgType string, payload interface{}) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	data, err := json.Marshal(Message{
		Type:    msgType,
		Payload: raw,
	})
	if err != nil {
		return err
	}

	if len(data) > MaxMessageSize {
		return fmt.Errorf("message exceeds maximum size")
	}

	data = append(data, '\n')

	n.sendMu.Lock()
	defer n.sendMu.Unlock()

	if err := conn.SetWriteDeadline(time.Now().Add(WriteTimeout)); err != nil {
		return err
	}

	for len(data) > 0 {
		written, err := conn.Write(data)
		if err != nil {
			return err
		}

		if written == 0 {
			return fmt.Errorf("connection closed during write")
		}

		data = data[written:]
	}

	return nil
}

func (n *Node) isHandshaked(conn net.Conn) bool {
	key := conn.RemoteAddr().String()

	n.peerMu.Lock()
	defer n.peerMu.Unlock()

	return n.handshakes[key]
}

func (n *Node) hasVersionReceived(conn net.Conn) bool {
	key := conn.RemoteAddr().String()

	n.peerMu.Lock()
	defer n.peerMu.Unlock()

	return n.versionReceived[key]
}

func (n *Node) markVersionReceived(conn net.Conn) {
	key := conn.RemoteAddr().String()

	n.peerMu.Lock()
	n.versionReceived[key] = true
	n.peerMu.Unlock()
}

func (n *Node) markHandshaked(conn net.Conn) {
	key := conn.RemoteAddr().String()

	n.peerMu.Lock()
	n.handshakes[key] = true
	n.peerMu.Unlock()
}

func (n *Node) broadcastExcept(msgType string, payload interface{}, exclude net.Conn) {
	n.peerMu.Lock()

	connections := make([]net.Conn, 0, len(n.peers))

	for key, conn := range n.peers {
		if !n.handshakes[key] || conn == exclude {
			continue
		}

		connections = append(connections, conn)
	}

	n.peerMu.Unlock()

	for _, conn := range connections {
		if err := n.send(conn, msgType, payload); err != nil {
			_ = conn.Close()
		}
	}
}

func (n *Node) broadcast(msgType string, payload interface{}) {
	n.broadcastExcept(msgType, payload, nil)
}

func (n *Node) handleMessage(conn net.Conn, msg Message) bool {
	switch msg.Type {

	case "version":
		if n.hasVersionReceived(conn) {
			fmt.Println("P2P: duplicate version message")
			return false
		}

		var p VersionPayload

		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return false
		}

		if p.NetworkID != NetworkID {
			fmt.Println("P2P: rejected peer with different network ID")
			return false
		}

		if p.ProtocolVersion < MinProtocolVersion ||
			p.MinProtocolVersion > ProtocolVersion ||
			p.ProtocolVersion < p.MinProtocolVersion ||
			p.MinProtocolVersion < 1 {
			fmt.Println("P2P: incompatible protocol version")
			return false
		}

		if p.Height < 1 || p.Tip == "" {
			return false
		}

		n.mu.Lock()

		if n.Chain == nil || len(n.Chain.Blocks) == 0 {
			n.mu.Unlock()
			return false
		}

		myHeight := len(n.Chain.Blocks)
		myTip := n.Chain.Blocks[myHeight-1].Hash

		n.mu.Unlock()

		n.markVersionReceived(conn)

		if err := n.send(conn, "verack", map[string]bool{
			"accepted": true,
		}); err != nil {
			return false
		}

		if p.Height > myHeight {
			if err := n.send(conn, "getblocks", GetBlocksPayload{
				From: myHeight,
			}); err != nil {
				return false
			}
		} else if p.Height == myHeight && p.Tip != myTip {
			fmt.Println("P2P: peer has a different chain tip at the same height")
		}

	case "verack":
		if !n.hasVersionReceived(conn) {
			fmt.Println("P2P: verack received before version")
			return false
		}

		if n.isHandshaked(conn) {
			fmt.Println("P2P: duplicate verack message")
			return false
		}

		var p struct {
			Accepted bool `json:"accepted"`
		}

		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return false
		}

		if !p.Accepted {
			return false
		}

		n.markHandshaked(conn)

	case "getblocks":
		if !n.isHandshaked(conn) {
			return false
		}

		var p GetBlocksPayload

		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return false
		}

		if p.From < 0 {
			return false
		}

		n.mu.Lock()

		if n.Chain == nil || p.From > len(n.Chain.Blocks) {
			n.mu.Unlock()
			return false
		}

		end := p.From + MaxBlockBatch

		if end > len(n.Chain.Blocks) {
			end = len(n.Chain.Blocks)
		}

		blocks := append([]block.Block(nil), n.Chain.Blocks[p.From:end]...)

		n.mu.Unlock()

		if len(blocks) > 0 {
			if err := n.send(conn, "blocks", BlocksPayload{
				Blocks: blocks,
			}); err != nil {
				return false
			}
		}

	case "blocks":
		if !n.isHandshaked(conn) {
			return false
		}

		var p BlocksPayload

		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return false
		}

		if len(p.Blocks) == 0 || len(p.Blocks) > MaxBlockBatch {
			return false
		}

		n.mu.Lock()

		if n.Chain == nil {
			n.mu.Unlock()
			return false
		}

		candidate := *n.Chain
		candidate.Blocks = append([]block.Block(nil), n.Chain.Blocks...)

		for _, incoming := range p.Blocks {
			if incoming.Index != len(candidate.Blocks) {
				n.mu.Unlock()
				fmt.Println("P2P: unexpected block index")
				return false
			}

			candidate.Blocks = append(candidate.Blocks, incoming)
		}

		if err := candidate.Validate(); err != nil {
			n.mu.Unlock()
			fmt.Println("P2P: rejected invalid chain:", err)
			return false
		}

		if err := storage.Save(n.ChainFile, &candidate); err != nil {
			n.mu.Unlock()
			fmt.Println("P2P: failed to persist synchronized chain:", err)
			return false
		}

		n.Chain.Blocks = candidate.Blocks
		newHeight := len(n.Chain.Blocks)

		n.mu.Unlock()

		fmt.Printf("P2P: synchronized chain to height %d\n", newHeight)

		if len(p.Blocks) == MaxBlockBatch {
			if err := n.send(conn, "getblocks", GetBlocksPayload{
				From: newHeight,
			}); err != nil {
				return false
			}
		}

	case "inv":
		if !n.isHandshaked(conn) {
			return false
		}

		var p InvPayload

		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return false
		}

		if len(p.Hashes) == 0 || len(p.Hashes) > MaxInventoryEntries {
			return false
		}

		hashes := make([]string, 0, len(p.Hashes))
		seen := make(map[string]bool)

		for _, hash := range p.Hashes {
			if hash == "" || seen[hash] {
				continue
			}

			seen[hash] = true
			hashes = append(hashes, hash)
		}

		if len(hashes) > 0 {
			if err := n.send(conn, "getdata", GetDataPayload{
				Hashes: hashes,
			}); err != nil {
				return false
			}
		}

	case "getdata":
		if !n.isHandshaked(conn) {
			return false
		}

		var p GetDataPayload

		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return false
		}

		if len(p.Hashes) == 0 || len(p.Hashes) > MaxInventoryEntries {
			return false
		}

		n.mu.Lock()

		if n.Mempool == nil {
			n.mu.Unlock()
			return false
		}

		var transactions []tx.Transaction

		for _, transaction := range n.Mempool.Txs {
			if contains(p.Hashes, transaction.Hash()) {
				transactions = append(transactions, transaction)
			}
		}

		n.mu.Unlock()

		for _, transaction := range transactions {
			if err := n.send(conn, "tx", TxPayload{
				Tx: transaction,
			}); err != nil {
				return false
			}
		}

	case "tx":
		if !n.isHandshaked(conn) {
			return false
		}

		var p TxPayload

		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return false
		}

		if !p.Tx.Verify() {
			return false
		}

		n.mu.Lock()

		if n.Chain == nil || n.Mempool == nil {
			n.mu.Unlock()
			return false
		}

		st := n.buildStateLocked()
		err := n.Mempool.Add(p.Tx, st)

		if err == nil {
			err = n.saveLocked()
		}

		n.mu.Unlock()

		if err == nil {
			n.broadcastExcept("inv", InvPayload{
				Hashes: []string{p.Tx.Hash()},
			}, conn)
		}

	default:
		fmt.Println("P2P: unknown message type:", msg.Type)
		return false
	}

	return true
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}

	return false
}

func (n *Node) BroadcastTx(transaction tx.Transaction) {
	n.broadcast("inv", InvPayload{
		Hashes: []string{transaction.Hash()},
	})
}

func (n *Node) Peers() int {
	n.peerMu.Lock()
	defer n.peerMu.Unlock()

	count := 0

	for key := range n.peers {
		if n.handshakes[key] {
			count++
		}
	}

	return count
}
