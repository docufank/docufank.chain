package p2p

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"sync"

	"github.com/docufank/docufank.chain/internal/block"
	"github.com/docufank/docufank.chain/internal/chain"
	"github.com/docufank/docufank.chain/internal/mempool"
	"github.com/docufank/docufank.chain/internal/state"
	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/tx"
)

type Message struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type VersionPayload struct {
	Height int    `json:"height"`
	Tip    string `json:"tip"`
}

type BlocksPayload struct {
	Blocks []json.RawMessage `json:"blocks"`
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

type Node struct {
	mu          sync.Mutex
	Chain       *chain.Chain
	Mempool     *mempool.Mempool
	ChainFile   string
	MempoolFile string
	peers       map[string]net.Conn
	peerMu      sync.Mutex
}

func NewNode(c *chain.Chain, m *mempool.Mempool, chainFile, mempoolFile string) *Node {
	return &Node{
		Chain:       c,
		Mempool:     m,
		ChainFile:   chainFile,
		MempoolFile: mempoolFile,
		peers:       map[string]net.Conn{},
	}
}

func (n *Node) buildState() *state.State {
	st := state.New()
	st.ApplyGenesis(n.Chain.Alloc)
	for i := 1; i < len(n.Chain.Blocks); i++ {
		for _, t := range n.Chain.Blocks[i].Transactions {
			st.ApplyTx(t.From, t.To, t.Amount, t.Nonce)
		}
	}
	return st
}

func (n *Node) save() {
	_ = storage.Save(n.ChainFile, n.Chain)
	data, err := json.MarshalIndent(n.Mempool, "", "  ")
	if err == nil {
		_ = os.WriteFile(n.MempoolFile, data, 0644)
	}
}

func (n *Node) Listen(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go n.handleConn(conn)
		}
	}()
	return nil
}

func (n *Node) Connect(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}
	go n.handleConn(conn)
	return nil
}

func (n *Node) handleConn(conn net.Conn) {
	n.peerMu.Lock()
	n.peers[conn.RemoteAddr().String()] = conn
	n.peerMu.Unlock()
	defer func() {
		n.peerMu.Lock()
		delete(n.peers, conn.RemoteAddr().String())
		n.peerMu.Unlock()
		conn.Close()
	}()

	n.send(conn, "version", VersionPayload{
		Height: len(n.Chain.Blocks),
		Tip:    n.Chain.Blocks[len(n.Chain.Blocks)-1].Hash,
	})

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)
	for scanner.Scan() {
		var msg Message
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			continue
		}
		n.handleMessage(conn, msg)
	}
}

func (n *Node) send(conn net.Conn, msgType string, payload interface{}) {
	raw, _ := json.Marshal(payload)
	msg := Message{Type: msgType, Payload: raw}
	data, _ := json.Marshal(msg)
	data = append(data, '\n')
	_, _ = conn.Write(data)
}

func (n *Node) broadcast(msgType string, payload interface{}) {
	n.peerMu.Lock()
	conns := make([]net.Conn, 0, len(n.peers))
	for _, c := range n.peers {
		conns = append(conns, c)
	}
	n.peerMu.Unlock()
	for _, c := range conns {
		n.send(c, msgType, payload)
	}
}

func (n *Node) handleMessage(conn net.Conn, msg Message) {
	switch msg.Type {
	case "version":
		var p VersionPayload
		_ = json.Unmarshal(msg.Payload, &p)
		n.send(conn, "verack", nil)
		n.mu.Lock()
		myHeight := len(n.Chain.Blocks)
		n.mu.Unlock()
		if p.Height > myHeight {
			n.send(conn, "getblocks", map[string]int{"from": myHeight})
		}
	case "verack":
	case "getblocks":
		var p struct {
			From int `json:"from"`
		}
		_ = json.Unmarshal(msg.Payload, &p)
		n.mu.Lock()
		var blocks []json.RawMessage
		for i := p.From; i < len(n.Chain.Blocks); i++ {
			raw, _ := json.Marshal(n.Chain.Blocks[i])
			blocks = append(blocks, raw)
		}
		n.mu.Unlock()
		n.send(conn, "blocks", BlocksPayload{Blocks: blocks})
	case "blocks":
		var p BlocksPayload
		_ = json.Unmarshal(msg.Payload, &p)
		for _, raw := range p.Blocks {
			var b block.Block
			if err := json.Unmarshal(raw, &b); err != nil {
				continue
			}
			n.mu.Lock()
			if b.Index == len(n.Chain.Blocks) {
				n.Chain.Blocks = append(n.Chain.Blocks, b)
			}
			n.mu.Unlock()
		}
		n.mu.Lock()
		if err := n.Chain.Validate(); err == nil {
			n.save()
		} else {
			fmt.Println("P2P: invalid chain from peer:", err)
		}
		n.mu.Unlock()
	case "inv":
		var p InvPayload
		_ = json.Unmarshal(msg.Payload, &p)
		n.send(conn, "getdata", GetDataPayload{Hashes: p.Hashes})
	case "getdata":
		var p GetDataPayload
		_ = json.Unmarshal(msg.Payload, &p)
		n.mu.Lock()
		for _, t := range n.Mempool.Txs {
			if contains(p.Hashes, t.Hash()) {
				n.send(conn, "tx", TxPayload{Tx: t})
			}
		}
		n.mu.Unlock()
	case "tx":
		var p TxPayload
		_ = json.Unmarshal(msg.Payload, &p)
		n.mu.Lock()
		st := n.buildState()
		if err := n.Mempool.Add(p.Tx, st); err == nil {
			n.save()
			n.broadcast("inv", InvPayload{Hashes: []string{p.Tx.Hash()}})
		}
		n.mu.Unlock()
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (n *Node) BroadcastTx(t tx.Transaction) {
	n.broadcast("inv", InvPayload{Hashes: []string{t.Hash()}})
}

func (n *Node) Peers() int {
	n.peerMu.Lock()
	defer n.peerMu.Unlock()
	return len(n.peers)
}
