package p2p_utxo

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

const (
	miningJobTTL          = 10 * time.Minute
	maxMiningJobs         = 256
	maxMiningRequestBytes = 1 << 20
)

type miningJob struct {
	block      utxoblock.BlockV2
	expiresAt  time.Time
	submitting bool
}
type MiningAPI struct {
	node  *Node
	token string
	mu    sync.Mutex
	jobs  map[string]miningJob
}
type templateRequest struct {
	MinerAddress string `json:"miner_address"`
}
type templateResponse struct {
	JobID     string            `json:"job_id"`
	ExpiresAt time.Time         `json:"expires_at"`
	NetworkID string            `json:"network_id"`
	Template  utxoblock.BlockV2 `json:"template"`
}
type submitRequest struct {
	JobID string `json:"job_id"`
	Nonce uint64 `json:"nonce"`
	Hash  string `json:"hash"`
}

// NewMiningAPIHandler builds an authenticated HTTP handler. Use TLS or bind
// only to loopback/private trusted networks; this function opens no listener.
func NewMiningAPIHandler(node *Node, token string) (http.Handler, error) {
	if node == nil {
		return nil, errors.New("mining API node is nil")
	}
	if len(token) < 32 {
		return nil, errors.New("mining API token must contain at least 32 characters")
	}
	api := &MiningAPI{node: node, token: token, jobs: make(map[string]miningJob)}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", api.health)
	mux.HandleFunc("/v1/mining/template", api.template)
	mux.HandleFunc("/v1/mining/submit", api.submit)
	return mux, nil
}
func (a *MiningAPI) authorized(r *http.Request) bool {
	const prefix = "Bearer "
	value := r.Header.Get("Authorization")
	if !strings.HasPrefix(value, prefix) {
		return false
	}
	value = strings.TrimPrefix(value, prefix)
	return len(value) == len(a.token) && subtle.ConstantTimeCompare([]byte(value), []byte(a.token)) == 1
}
func (a *MiningAPI) health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !a.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	writeMiningJSON(w, http.StatusOK, map[string]any{"ok": true, "network": NetworkID, "height": a.node.Height()})
}
func (a *MiningAPI) template(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !a.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req templateRequest
	if err := decodeMiningJSON(w, r, &req); err != nil {
		http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}
	block, err := a.node.BuildMiningTemplate(r.Context(), req.MinerAddress)
	if err != nil {
		http.Error(w, "cannot build template: "+err.Error(), http.StatusConflict)
		return
	}
	id, err := newMiningJobID()
	if err != nil {
		http.Error(w, "cannot allocate job", http.StatusInternalServerError)
		return
	}
	expires := time.Now().Add(miningJobTTL)
	a.mu.Lock()
	a.pruneJobsLocked(time.Now())
	if len(a.jobs) >= maxMiningJobs {
		a.mu.Unlock()
		http.Error(w, "mining job capacity reached", http.StatusTooManyRequests)
		return
	}
	a.jobs[id] = miningJob{block: *block, expiresAt: expires}
	a.mu.Unlock()
	writeMiningJSON(w, http.StatusOK, templateResponse{JobID: id, ExpiresAt: expires, NetworkID: NetworkID, Template: *block})
}
func (a *MiningAPI) submit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !a.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req submitRequest
	if err := decodeMiningJSON(w, r, &req); err != nil {
		http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if req.JobID == "" || len(req.Hash) != 64 {
		http.Error(w, "job_id and 64-character hash are required", http.StatusBadRequest)
		return
	}
	now := time.Now()
	a.mu.Lock()
	a.pruneJobsLocked(now)
	job, ok := a.jobs[req.JobID]
	if !ok || !now.Before(job.expiresAt) {
		a.mu.Unlock()
		http.Error(w, "unknown or expired mining job", http.StatusGone)
		return
	}
	if job.submitting {
		a.mu.Unlock()
		http.Error(w, "mining job submission is already in progress", http.StatusConflict)
		return
	}
	job.submitting = true
	a.jobs[req.JobID] = job
	a.mu.Unlock()

	candidate := job.block
	candidate.Nonce = req.Nonce
	candidate.Hash = strings.ToLower(req.Hash)
	if err := candidate.ValidateProofOfWork(); err != nil {
		a.releaseMiningJob(req.JobID)
		http.Error(w, "proof of work rejected: "+err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err := a.node.SubmitMiningSolution(candidate); err != nil {
		a.releaseMiningJob(req.JobID)
		http.Error(w, "block rejected: "+err.Error(), http.StatusConflict)
		return
	}
	a.mu.Lock()
	delete(a.jobs, req.JobID)
	a.mu.Unlock()
	writeMiningJSON(w, http.StatusAccepted, map[string]any{"accepted": true, "height": candidate.Height, "hash": candidate.Hash})
}
func (a *MiningAPI) releaseMiningJob(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if job, ok := a.jobs[id]; ok {
		job.submitting = false
		a.jobs[id] = job
	}
}

func (a *MiningAPI) pruneJobsLocked(now time.Time) {
	for id, job := range a.jobs {
		if !now.Before(job.expiresAt) {
			delete(a.jobs, id)
		}
	}
}
func newMiningJobID() (string, error) {
	var id [32]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", fmt.Errorf("generate job ID: %w", err)
	}
	return hex.EncodeToString(id[:]), nil
}
func decodeMiningJSON(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxMiningRequestBytes)
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("multiple JSON values")
		}
		return err
	}
	return nil
}
func writeMiningJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
