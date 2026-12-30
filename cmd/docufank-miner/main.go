package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

type miningTemplateResponse struct {
	JobID     string              `json:"job_id"`
	ExpiresAt time.Time           `json:"expires_at"`
	NetworkID string              `json:"network_id"`
	Template  utxoblock.BlockV2 `json:"template"`
}

type submitResponse struct {
	Accepted bool   `json:"accepted"`
	Height   uint64 `json:"height"`
	Hash     string `json:"hash"`
}

type apiClient struct {
	baseURL string
	token   string
	http    *http.Client
}

func main() {
	apiURL := flag.String("api", "http://127.0.0.1:18335", "DOCU V2 Mining API base URL")
	address := flag.String("address", "", "DOCU payout address for mining rewards")
	workers := flag.Int("workers", runtime.NumCPU(), "number of CPU mining workers")
	flag.Parse()

	if strings.TrimSpace(*address) == "" {
		fmt.Fprintln(os.Stderr, "error: --address is required")
		flag.Usage()
		os.Exit(2)
	}
	if *workers < 1 || *workers > 4096 {
		fmt.Fprintln(os.Stderr, "error: --workers must be between 1 and 4096")
		os.Exit(2)
	}
	token := os.Getenv("DOCUFANK_MINING_API_TOKEN")
	if len(token) < 32 {
		fmt.Fprintln(os.Stderr, "error: DOCUFANK_MINING_API_TOKEN must contain at least 32 characters")
		os.Exit(2)
	}
	client, err := newAPIClient(*apiURL, token)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Println("DOCU V2 external CPU miner")
	fmt.Printf("API: %s | workers: %d\n", client.baseURL, *workers)
	fmt.Printf("Payout address: %s\n", *address)
	fmt.Println("Press Ctrl+C to stop.")

	if err := runMiner(ctx, client, *address, *workers); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "miner stopped:", err)
		os.Exit(1)
	}
	fmt.Println("Miner stopped.")
}

func newAPIClient(rawURL, token string) (*apiClient, error) {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(rawURL), "/"))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, errors.New("API URL must be an absolute http:// or https:// URL")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("API URL must not contain credentials, query parameters, or fragments")
	}
	if parsed.Scheme == "http" {
		host, _, splitErr := net.SplitHostPort(parsed.Host)
		if splitErr != nil {
			host = parsed.Host
		}
		ip := net.ParseIP(host)
		if !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
			return nil, errors.New("refusing to send bearer token over non-loopback plaintext HTTP; use HTTPS")
		}
	}
	if len(token) < 32 {
		return nil, errors.New("API token must contain at least 32 characters")
	}
	return &apiClient{
		baseURL: strings.TrimRight(parsed.String(), "/"),
		token:   token,
		http:    &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func (c *apiClient) request(ctx context.Context, path string, payload any, output any) (int, error) {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return 0, fmt.Errorf("encode API request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, map[bool]string{true: http.MethodGet, false: http.MethodPost}[payload == nil], c.baseURL+path, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("API request %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return resp.StatusCode, fmt.Errorf("API %s returned HTTP %d: %s", path, resp.StatusCode, strings.TrimSpace(string(message)))
	}
	if output != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(output); err != nil {
			return resp.StatusCode, fmt.Errorf("decode API response: %w", err)
		}
	}
	return resp.StatusCode, nil
}

func (c *apiClient) getTemplate(ctx context.Context, address string) (miningTemplateResponse, error) {
	var result miningTemplateResponse
	_, err := c.request(ctx, "/v1/mining/template", map[string]string{"miner_address": address}, &result)
	if err != nil {
		return result, err
	}
	if result.JobID == "" || result.Template.Difficulty > utxoblock.MaxBlockV2Difficulty {
		return result, errors.New("API returned an invalid mining template")
	}
	return result, nil
}

func (c *apiClient) submit(ctx context.Context, jobID string, block utxoblock.BlockV2) (submitResponse, int, error) {
	var result submitResponse
	status, err := c.request(ctx, "/v1/mining/submit", map[string]any{
		"job_id": jobID, "nonce": block.Nonce, "hash": block.Hash,
	}, &result)
	return result, status, err
}

func runMiner(ctx context.Context, client *apiClient, address string, workers int) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		job, err := client.getTemplate(ctx, address)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("request mining template: %w", err)
		}
		fmt.Printf("\nNew job %s | network=%s | height=%d | difficulty=%d | expires=%s\n",
			job.JobID, job.NetworkID, job.Template.Height, job.Template.Difficulty,
			job.ExpiresAt.Local().Format(time.RFC3339))

		var hashes atomic.Uint64
		started := time.Now()
		stopStats := make(chan struct{})
		statsDone := make(chan struct{})
		go func() {
			defer close(statsDone)
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			var previous uint64
			for {
				select {
				case <-ticker.C:
					total := hashes.Load()
					rate := float64(total-previous) / 5
					previous = total
					fmt.Printf("\rSearching nonce | %.0f H/s | total %d hashes", rate, total)
				case <-stopStats:
					return
				case <-ctx.Done():
					return
				}
			}
		}()

		solution, err := searchNonce(ctx, job.Template, workers, &hashes)
		close(stopStats)
		<-statsDone
		fmt.Println()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		elapsed := time.Since(started)
		fmt.Printf("Proof of work found: nonce=%d hash=%s (%.2f seconds, %d hashes)\n",
			solution.Nonce, solution.Hash, elapsed.Seconds(), hashes.Load())

		result, status, err := client.submit(ctx, job.JobID, solution)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if status == http.StatusConflict || status == http.StatusGone {
				fmt.Println("Job became stale or expired; requesting a fresh template.")
				continue
			}
			return fmt.Errorf("submit solution: %w", err)
		}
		if !result.Accepted {
			return errors.New("API returned success without accepting the block")
		}
		fmt.Printf("BLOCK ACCEPTED | height=%d | hash=%s\n", result.Height, result.Hash)
	}
}

func searchNonce(ctx context.Context, template utxoblock.BlockV2, workers int, hashes *atomic.Uint64) (utxoblock.BlockV2, error) {
	if workers < 1 {
		return utxoblock.BlockV2{}, errors.New("worker count must be positive")
	}
	if template.Difficulty > utxoblock.MaxBlockV2Difficulty {
		return utxoblock.BlockV2{}, errors.New("template difficulty is out of range")
	}
	target := strings.Repeat("0", int(template.Difficulty))
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var once sync.Once
	var result utxoblock.BlockV2
	found := make(chan struct{})
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			nonce := template.Nonce
			offset := uint64(workerID)
			if ^uint64(0)-nonce < offset {
				return
			}
			nonce += offset
			stride := uint64(workers)
			for {
				if workCtx.Err() != nil {
					return
				}
				candidate := template
				candidate.Nonce = nonce
				candidate.Hash = candidate.CalculateHash()
				hashes.Add(1)
				if candidate.Hash == "" {
					return
				}
				if strings.HasPrefix(candidate.Hash, target) {
					once.Do(func() {
						result = candidate
						close(found)
						cancel()
					})
					return
				}
				if ^uint64(0)-nonce < stride {
					return
				}
				nonce += stride
			}
		}(worker)
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-found:
		<-done
		return result, nil
	case <-done:
		select {
		case <-found:
			return result, nil
		default:
		}
		if ctx.Err() != nil {
			return utxoblock.BlockV2{}, ctx.Err()
		}
		return utxoblock.BlockV2{}, errors.New("nonce space exhausted without a valid proof of work")
	case <-ctx.Done():
		<-done
		return utxoblock.BlockV2{}, ctx.Err()
	}
}
