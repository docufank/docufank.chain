package p2p_utxo

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/docufank/docufank.chain/internal/storage"
)

func startOneShotSyncCutProxy(t *testing.T, upstream string) (string, <-chan struct{}) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cut := make(chan struct{})
	var cutOnce sync.Once
	var first atomic.Bool
	first.Store(true)

	go func() {
		defer listener.Close()
		for {
			downstream, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			upstreamConn, dialErr := net.DialTimeout("tcp", upstream, time.Second)
			if dialErr != nil {
				_ = downstream.Close()
				continue
			}
			if first.CompareAndSwap(true, false) {
				go func() {
					defer downstream.Close()
					defer upstreamConn.Close()
					done := make(chan struct{})
					go func() {
						_, _ = io.Copy(upstreamConn, downstream)
						close(done)
					}()
					reader := bufio.NewReader(upstreamConn)
					for {
						line, readErr := reader.ReadBytes('\n')
						if len(line) > 0 {
							if _, writeErr := downstream.Write(line); writeErr != nil {
								return
							}
							var message Message
							if json.Unmarshal(line, &message) == nil && message.Type == "blocks" {
								cutOnce.Do(func() { close(cut) })
								return
							}
						}
						if readErr != nil {
							return
						}
					}
				}()
				continue
			}
			go func() {
				defer downstream.Close()
				defer upstreamConn.Close()
				done := make(chan struct{}, 1)
				go func() {
					_, _ = io.Copy(upstreamConn, downstream)
					done <- struct{}{}
				}()
				_, _ = io.Copy(downstream, upstreamConn)
				_ = downstream.Close()
				_ = upstreamConn.Close()
				<-done
			}()
		}
	}()
	t.Cleanup(func() { _ = listener.Close() })
	return listener.Addr().String(), cut
}

func TestLiveSyncInterruptedMidBatchRecoversAfterReconnect(t *testing.T) {
	// More than one protocol batch ensures the first connection is cut while
	// the node is still receiving a multi-batch Genesis-bound history.
	sourceChain := buildTestChain(t, MaxBlockBatch+3, 0)
	sourcePath := filepath.Join(t.TempDir(), "fault-source.json")
	clientPath := filepath.Join(t.TempDir(), "fault-client.json")
	if err := storage.SaveV2(sourcePath, sourceChain); err != nil {
		t.Fatal(err)
	}
	genesis, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.SaveV2(clientPath, genesis); err != nil {
		t.Fatal(err)
	}

	source, err := NewNode(sourceChain, sourcePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	client, err := NewNode(genesis, clientPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	if err := source.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	source.peersMu.Lock()
	upstream := source.listener.Addr().String()
	source.peersMu.Unlock()
	proxyAddress, cut := startOneShotSyncCutProxy(t, upstream)

	if err := client.AddSeed(proxyAddress); err != nil {
		t.Fatal(err)
	}
	select {
	case <-cut:
	case <-time.After(10 * time.Second):
		t.Fatal("fault proxy did not interrupt the first block batch")
	}

	// A failed first session must not activate an incomplete chain.
	if got := client.Height(); got != 0 && got != uint64(MaxBlockBatch) {
		t.Fatalf("unexpected active height during interrupted sync: %d", got)
	}
	// The reconnect loop must establish a fresh session and replay the complete
	// chain from Genesis before committing the remote tip.
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		if client.Height() == uint64(len(sourceChain.Blocks)-1) && client.Peers() == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got, want := client.Height(), uint64(len(sourceChain.Blocks)-1); got != want {
		t.Fatalf("client did not recover after mid-batch disconnect: height=%d want=%d", got, want)
	}

	verified, _, err := storage.LoadV2Verified(clientPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("recovered chain failed replay verification: %v", err)
	}
	if got, want := verified.Blocks[len(verified.Blocks)-1].Hash, sourceChain.Blocks[len(sourceChain.Blocks)-1].Hash; got != want {
		t.Fatalf("recovered tip=%s want=%s", got, want)
	}
}
