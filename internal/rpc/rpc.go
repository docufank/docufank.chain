package rpc

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"

	"github.com/docufank/docufank.chain/internal/chain"
	"github.com/docufank/docufank.chain/internal/mempool"
	"github.com/docufank/docufank.chain/internal/p2p"
	"github.com/docufank/docufank.chain/internal/state"
	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/tx"
)

type Server struct {
	Chain       *chain.Chain
	Mempool     *mempool.Mempool
	ChainFile   string
	MempoolFile string
	Node        *p2p.Node
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  interface{}     `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (s *Server) buildState() *state.State {
	st := state.New()
	st.ApplyGenesis(s.Chain.Alloc)
	for i := 1; i < len(s.Chain.Blocks); i++ {
		for _, t := range s.Chain.Blocks[i].Transactions {
			st.ApplyTx(t.From, t.To, t.Amount, t.Nonce)
		}
	}
	return st
}

func (s *Server) save() error {
	if err := chainSave(s.ChainFile, s.Chain); err != nil {
		return err
	}
	return mempoolSave(s.MempoolFile, s.Mempool)
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, nil, -32700, "parse error")
			return
		}
		result, err := s.dispatch(req.Method, req.Params)
		if err != nil {
			writeError(w, req.ID, -32000, err.Error())
			return
		}
		writeResult(w, req.ID, result)
	})
}

func (s *Server) dispatch(method string, params json.RawMessage) (interface{}, error) {
	switch method {
	case "getblockchaininfo":
		return map[string]interface{}{
			"blocks":     len(s.Chain.Blocks),
			"difficulty": chain.DefaultDifficulty,
			"alloc":      s.Chain.Alloc,
		}, nil
	case "getblockcount":
		return len(s.Chain.Blocks), nil
	case "getmempoolinfo":
		return map[string]interface{}{
			"size": len(s.Mempool.Txs),
		}, nil
	case "getbalance":
		var p struct {
			Address string `json:"address"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, fmt.Errorf("invalid params")
		}
		st := s.buildState()
		return map[string]interface{}{
			"address": p.Address,
			"balance": st.Balance(p.Address),
			"nonce":   st.Nonce(p.Address),
		}, nil
	case "sendrawtransaction":
		var p struct {
			From       string `json:"from"`
			FromPublic string `json:"from_public"`
			To         string `json:"to"`
			Amount     int64  `json:"amount"`
			Nonce      int64  `json:"nonce"`
			Signature  string `json:"signature"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, fmt.Errorf("invalid params")
		}
		t := tx.Transaction{
			From:       p.From,
			FromPublic: p.FromPublic,
			To:         p.To,
			Amount:     p.Amount,
			Nonce:      p.Nonce,
			Signature:  p.Signature,
		}
		st := s.buildState()
		if err := s.Mempool.Add(t, st); err != nil {
			return nil, err
		}
		if err := s.save(); err != nil {
			return nil, err
		}
		if s.Node != nil {
			s.Node.BroadcastTx(t)
		}
		return t.Hash(), nil
	case "getblocktemplate":
		txs := s.Mempool.Sorted()
		prev := s.Chain.Blocks[len(s.Chain.Blocks)-1]
		return map[string]interface{}{
			"prev_hash":    prev.Hash,
			"index":        len(s.Chain.Blocks),
			"difficulty":   chain.DefaultDifficulty,
			"transactions": txs,
		}, nil
	case "addnode":
		var p struct {
			Addr string `json:"addr"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, fmt.Errorf("invalid params")
		}
		if s.Node == nil {
			return nil, fmt.Errorf("p2p not enabled")
		}
		if err := s.Node.Connect(p.Addr); err != nil {
			return nil, err
		}
		return "connected", nil
	case "getpeerinfo":
		if s.Node == nil {
			return map[string]interface{}{"peers": 0}, nil
		}
		return map[string]interface{}{"peers": s.Node.Peers()}, nil
	case "submitblock":
		var p struct {
			Transactions []tx.Transaction `json:"transactions"`
			Difficulty   int              `json:"difficulty"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, fmt.Errorf("invalid params")
		}
		st := s.buildState()
		b, err := s.Chain.MineFromMempool(s.Mempool, st, p.Difficulty)
		if err != nil {
			return nil, err
		}
		if err := s.save(); err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"index": b.Index,
			"hash":  b.Hash,
		}, nil
	default:
		return nil, fmt.Errorf("unknown method: %s", method)
	}
}

func writeResult(w http.ResponseWriter, id json.RawMessage, result interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	})
}

func writeError(w http.ResponseWriter, id json.RawMessage, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcError{Code: code, Message: msg},
	})
}

func chainSave(path string, c *chain.Chain) error {
	return storage.Save(path, c)
}

func mempoolSave(path string, m *mempool.Mempool) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}
