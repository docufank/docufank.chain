package p2p_utxo

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/monetary"
	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
	"github.com/docufank/docufank.chain/internal/wallet"
)

func buildTestChain(t *testing.T, count int, timestampOffset int64) *storage.DatabaseV2 {
	return buildTestChainToAddress(t, count, timestampOffset, utxoblock.GenesisWalletAddress)
}

func buildTestChainToAddress(t *testing.T, count int, timestampOffset int64, minerAddress string) *storage.DatabaseV2 {
	t.Helper()
	genesisDB, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	blocks := []utxoblock.BlockV2{genesisDB.Blocks[0]}
	for height := 1; height <= count; height++ {
		reward, err := monetary.Subsidy(height)
		if err != nil {
			t.Fatal(err)
		}
		blockMinerAddress := minerAddress
		if height > 1 {
			keyPair, err := crypto.GenerateKeyPair()
			if err != nil {
				t.Fatal(err)
			}
			blockMinerAddress = wallet.AddressFromPublic(keyPair.Public)
		}
		coinbase := utxo.Transaction{
			Version:  1,
			Coinbase: true,
			Inputs:   []utxo.TxInput{},
			Outputs: []utxo.TxOutput{{
				Value:   reward,
				Address: blockMinerAddress,
			}},
		}
		previous := blocks[len(blocks)-1]
		block, err := utxoblock.NewBlockV2(
			uint64(height),
			previous.Hash,
			[]utxo.Transaction{coinbase},
			2,
		)
		if err != nil {
			t.Fatal(err)
		}
		block.Timestamp += timestampOffset
		if err := block.Mine(); err != nil {
			t.Fatal(err)
		}
		blocks = append(blocks, *block)
	}
	candidate, err := storage.BuildDatabaseV2FromBlocks(blocks, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("build candidate chain: %v", err)
	}
	return candidate
}

func TestTwoNodesSynchronizeAndReorganizeToHigherWork(t *testing.T) {
	// The local node starts on a different valid one-block fork. The peer
	// offers a two-block chain with strictly greater cumulative work.
	serverChain := buildTestChain(t, 2, 0)
	clientChain := buildTestChain(t, 1, 100)
	if serverChain.Blocks[1].Hash == clientChain.Blocks[1].Hash {
		t.Fatal("test setup did not create divergent forks")
	}

	serverPath := filepath.Join(t.TempDir(), "server-chain.json")
	clientPath := filepath.Join(t.TempDir(), "client-chain.json")
	if err := storage.SaveV2(serverPath, serverChain); err != nil {
		t.Fatal(err)
	}
	if err := storage.SaveV2(clientPath, clientChain); err != nil {
		t.Fatal(err)
	}

	server, err := NewNode(serverChain, serverPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewNode(clientChain, clientPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	defer client.Close()

	if err := server.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	server.peersMu.Lock()
	address := server.listener.Addr().String()
	server.peersMu.Unlock()

	if err := client.Connect(address); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if client.Height() == 2 && client.Peers() == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := client.Height(); got != 2 {
		t.Fatalf("client height = %d, want reorganized height 2", got)
	}
	if got := client.Peers(); got != 1 {
		t.Fatalf("client peers = %d, want 1 ready peer", got)
	}

	verified, _, err := storage.LoadV2Verified(clientPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("reorganized chain failed full replay: %v", err)
	}
	if verified.Blocks[1].Hash != serverChain.Blocks[1].Hash ||
		verified.Blocks[2].Hash != serverChain.Blocks[2].Hash {
		t.Fatal("client did not reorganize to the higher-work peer chain")
	}
}

func TestTransactionRelayBetweenTwoNodes(t *testing.T) {
	keyPair, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	address := wallet.AddressFromPublic(keyPair.Public)
	sharedChain := buildTestChainToAddress(t, 1, 0, address)
	coinbaseID, err := sharedChain.Blocks[1].Transactions[0].ID()
	if err != nil {
		t.Fatal(err)
	}
	transaction := utxo.Transaction{
		Version: 1,
		Inputs: []utxo.TxInput{{
			PreviousOutPoint: utxo.OutPoint{TxID: coinbaseID, Index: 0},
		}},
		Outputs: []utxo.TxOutput{{
			Value:   sharedChain.Blocks[1].Transactions[0].Outputs[0].Value - 1,
			Address: address,
		}},
	}
	if err := transaction.SignInput(0, keyPair.Private); err != nil {
		t.Fatal(err)
	}
	txID, err := transaction.ID()
	if err != nil {
		t.Fatal(err)
	}

	serverPath := filepath.Join(t.TempDir(), "relay-server.json")
	clientPath := filepath.Join(t.TempDir(), "relay-client.json")
	if err := storage.SaveV2(serverPath, sharedChain); err != nil {
		t.Fatal(err)
	}
	if err := storage.SaveV2(clientPath, sharedChain); err != nil {
		t.Fatal(err)
	}
	server, err := NewNode(sharedChain, serverPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewNode(sharedChain, clientPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	defer client.Close()

	if err := server.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	server.peersMu.Lock()
	address = server.listener.Addr().String()
	server.peersMu.Unlock()
	if err := client.Connect(address); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && (server.Peers() != 1 || client.Peers() != 1) {
		time.Sleep(10 * time.Millisecond)
	}
	if err := client.BroadcastTransaction(transaction); err != nil {
		t.Fatalf("broadcast transaction: %v", err)
	}

	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !server.Mempool().Has(txID) {
		time.Sleep(10 * time.Millisecond)
	}
	if !server.Mempool().Has(txID) {
		t.Fatal("remote node did not accept relayed UTXO transaction")
	}
}

func TestSeedPeerReconnectsAfterRemoteRestart(t *testing.T) {
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	serverPath := filepath.Join(t.TempDir(), "seed-server.json")
	clientPath := filepath.Join(t.TempDir(), "seed-client.json")
	if err := storage.SaveV2(serverPath, db); err != nil {
		t.Fatal(err)
	}
	if err := storage.SaveV2(clientPath, db); err != nil {
		t.Fatal(err)
	}

	server, err := NewNode(db, serverPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	server.peersMu.Lock()
	address := server.listener.Addr().String()
	server.peersMu.Unlock()

	client, err := NewNode(db, clientPath, nil)
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.AddSeed(address); err != nil {
		server.Close()
		t.Fatal(err)
	}

	waitForPeerCount(t, client, 1, 5*time.Second)
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	waitForPeerCount(t, client, 0, 3*time.Second)

	restarted, err := NewNode(db, serverPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if err := restarted.Listen(address); err != nil {
		t.Fatalf("restart seed listener on %s: %v", address, err)
	}
	waitForPeerCount(t, client, 1, 8*time.Second)
}

func waitForPeerCount(t *testing.T, node *Node, want int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if node.Peers() == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("peer count = %d, want %d", node.Peers(), want)
}

func TestPeerDiscoveryGossipsKnownSeed(t *testing.T) {
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	newNode := func(name string) *Node {
		t.Helper()
		node, err := NewNode(db, filepath.Join(t.TempDir(), name+".json"), nil)
		if err != nil {
			t.Fatal(err)
		}
		return node
	}

	seed := newNode("seed")
	bootstrap := newNode("bootstrap")
	joining := newNode("joining")
	defer seed.Close()
	defer bootstrap.Close()
	defer joining.Close()

	if err := seed.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	seed.peersMu.Lock()
	seedAddress := seed.listener.Addr().String()
	seed.peersMu.Unlock()

	if err := bootstrap.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	bootstrap.peersMu.Lock()
	bootstrapAddress := bootstrap.listener.Addr().String()
	bootstrap.peersMu.Unlock()

	if err := bootstrap.AddSeed(seedAddress); err != nil {
		t.Fatal(err)
	}
	waitForPeerCount(t, bootstrap, 1, 5*time.Second)

	if err := joining.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	if err := joining.Connect(bootstrapAddress); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if joining.Peers() >= 2 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("peer discovery did not connect joining node to advertised seed; peers=%d", joining.Peers())
}

func TestMinedBlockRelaysToPeer(t *testing.T) {
	sharedChain := buildTestChain(t, 1, 0)
	serverPath := filepath.Join(t.TempDir(), "live-relay-server.json")
	minerPath := filepath.Join(t.TempDir(), "live-relay-miner.json")
	if err := storage.SaveV2(serverPath, sharedChain); err != nil {
		t.Fatal(err)
	}
	if err := storage.SaveV2(minerPath, sharedChain); err != nil {
		t.Fatal(err)
	}
	server, err := NewNode(sharedChain, serverPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	miner, err := NewNode(sharedChain, minerPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	defer miner.Close()

	if err := server.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	server.peersMu.Lock()
	address := server.listener.Addr().String()
	server.peersMu.Unlock()
	if err := miner.Connect(address); err != nil {
		t.Fatal(err)
	}
	waitForPeerCount(t, server, 1, 5*time.Second)
	waitForPeerCount(t, miner, 1, 5*time.Second)

	mined, err := miner.MineOnce(utxoblock.GenesisWalletAddress)
	if err != nil {
		t.Fatalf("mine V2 block: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && server.Height() != mined.Height {
		time.Sleep(10 * time.Millisecond)
	}
	if server.Height() != mined.Height {
		t.Fatalf("remote height = %d, want %d after live block relay", server.Height(), mined.Height)
	}
	remote, _, err := storage.LoadV2Verified(serverPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("remote relayed chain failed replay: %v", err)
	}
	if remote.Blocks[len(remote.Blocks)-1].Hash != mined.Hash {
		t.Fatal("remote node did not persist the relayed block")
	}
}

func TestThreeNodesConvergeOnSameChainWithSeparateDatabases(t *testing.T) {
	// Three independent node instances start from separate Genesis databases.
	// Bootstrap mines a longer chain; the other two must independently sync it.
	sourceChain := buildTestChain(t, 2, 0)
	makeNode := func(name string) *Node {
		t.Helper()
		db, err := storage.NewDatabaseV2()
		if err != nil {
			t.Fatalf("create %s database: %v", name, err)
		}
		path := filepath.Join(t.TempDir(), name+".json")
		if err := storage.SaveV2(path, db); err != nil {
			t.Fatalf("persist %s genesis: %v", name, err)
		}
		node, err := NewNode(db, path, storage.ConsensusDifficultyRuleV2)
		if err != nil {
			t.Fatalf("create %s node: %v", name, err)
		}
		t.Cleanup(func() { _ = node.Close() })
		return node
	}

	sourcePath := filepath.Join(t.TempDir(), "source.json")
	if err := storage.SaveV2(sourcePath, sourceChain); err != nil {
		t.Fatal(err)
	}
	source, err := NewNode(sourceChain, sourcePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })

	middle := makeNode("middle")
	joining := makeNode("joining")

	if err := source.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	source.peersMu.Lock()
	sourceAddress := source.listener.Addr().String()
	source.peersMu.Unlock()

	if err := middle.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	if err := middle.AddSeed(sourceAddress); err != nil {
		t.Fatal(err)
	}
	waitForPeerCount(t, middle, 1, 5*time.Second)

	middle.peersMu.Lock()
	middleAddress := middle.listener.Addr().String()
	middle.peersMu.Unlock()
	if err := joining.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	if err := joining.Connect(middleAddress); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if middle.Height() == 2 && joining.Height() == 2 &&
			middle.Peers() >= 1 && joining.Peers() >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	for name, node := range map[string]*Node{"middle": middle, "joining": joining} {
		if got := node.Height(); got != 2 {
			t.Fatalf("%s height = %d, want 2", name, got)
		}
		node.mu.RLock()
		tip := node.db.Blocks[len(node.db.Blocks)-1].Hash
		node.mu.RUnlock()
		if tip != sourceChain.Blocks[2].Hash {
			t.Fatalf("%s tip = %s, want source tip %s", name, tip, sourceChain.Blocks[2].Hash)
		}
		path := filepath.Join(t.TempDir(), name+"-verified.json")
		node.mu.RLock()
		snapshot := node.db
		node.mu.RUnlock()
		if err := storage.SaveV2(path, snapshot); err != nil {
			t.Fatalf("%s persist converged chain: %v", name, err)
		}
		reloaded, _, err := storage.LoadV2Verified(path, storage.ConsensusDifficultyRuleV2)
		if err != nil {
			t.Fatalf("%s persisted chain failed replay: %v", name, err)
		}
		if reloaded.Blocks[2].Hash != sourceChain.Blocks[2].Hash {
			t.Fatalf("%s restart snapshot does not retain converged tip", name)
		}
	}
}
