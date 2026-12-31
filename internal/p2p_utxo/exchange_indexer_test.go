package p2p_utxo

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/monetary"
	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
	"github.com/docufank/docufank.chain/internal/wallet"
)

func TestExchangeIndexerPersistsAndReloadsGenesisIndex(t *testing.T) {
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatalf("create V2 database: %v", err)
	}
	path := filepath.Join(t.TempDir(), "exchange-index.json")
	indexer, err := NewExchangeIndexer(path)
	if err != nil {
		t.Fatalf("create indexer: %v", err)
	}
	if err := indexer.Sync(db.GenesisHash, db.Blocks); err != nil {
		t.Fatalf("sync genesis: %v", err)
	}

	reloaded, err := NewExchangeIndexer(path)
	if err != nil {
		t.Fatalf("reload indexer: %v", err)
	}
	if err := reloaded.Sync(db.GenesisHash, db.Blocks); err != nil {
		t.Fatalf("verify persisted index: %v", err)
	}
	if len(reloaded.snapshot.BlockHashes) != len(db.Blocks) {
		t.Fatalf("indexed block count = %d, want %d", len(reloaded.snapshot.BlockHashes), len(db.Blocks))
	}
	if len(db.UTXOs) == 0 {
		t.Fatal("genesis database has no UTXOs to verify")
	}
	address := db.UTXOs[0].Output.Address
	if got := len(reloaded.AddressUTXOs(address)); got == 0 {
		t.Fatalf("expected indexed genesis UTXOs for %s", address)
	}
}

func TestExchangeIndexerRejectsWrongGenesisAndBrokenLinks(t *testing.T) {
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatalf("create V2 database: %v", err)
	}
	indexer, err := NewExchangeIndexer(filepath.Join(t.TempDir(), "exchange-index.json"))
	if err != nil {
		t.Fatalf("create indexer: %v", err)
	}

	if err := indexer.Sync("not-the-genesis", db.Blocks); err == nil {
		t.Fatal("expected genesis mismatch to be rejected")
	}
	broken := append([]utxoblock.BlockV2(nil), db.Blocks...)
	broken[0].Hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := indexer.Sync(db.GenesisHash, broken); err == nil {
		t.Fatal("expected genesis mismatch to be rejected")
	}
}

func TestExchangeIndexerReorganizesAcrossRealSpendTransactions(t *testing.T) {
	oldChain, oldSpentAddress, oldReceiveAddress, oldTxID := buildExchangeSpendChain(t, 0)
	newChain, _, newReceiveAddress, newTxID := buildExchangeSpendChain(t, 1000)
	if oldChain.Blocks[1].Hash == newChain.Blocks[1].Hash {
		t.Fatal("test setup did not create competing forks")
	}

	indexer, err := NewExchangeIndexer(filepath.Join(t.TempDir(), "exchange-index.json"))
	if err != nil {
		t.Fatalf("create indexer: %v", err)
	}
	if err := indexer.Sync(oldChain.GenesisHash, oldChain.Blocks); err != nil {
		t.Fatalf("index original chain: %v", err)
	}
	if _, ok := indexer.Transaction(oldTxID); !ok {
		t.Fatal("original-chain spend transaction was not indexed")
	}
	if got := len(indexer.AddressUTXOs(oldReceiveAddress)); got != 1 {
		t.Fatalf("original receiver UTXOs = %d, want 1", got)
	}
	if got := len(indexer.AddressUTXOs(oldSpentAddress)); got != 0 {
		t.Fatalf("spent source address UTXOs = %d, want 0", got)
	}

	if err := indexer.Sync(newChain.GenesisHash, newChain.Blocks); err != nil {
		t.Fatalf("rebuild index after competing-chain reorganization: %v", err)
	}
	if _, ok := indexer.Transaction(oldTxID); ok {
		t.Fatal("stale-fork transaction remained visible after reorganization")
	}
	if _, ok := indexer.Transaction(newTxID); !ok {
		t.Fatal("new active-chain spend transaction was not indexed")
	}
	if got := len(indexer.AddressUTXOs(oldReceiveAddress)); got != 0 {
		t.Fatalf("stale-fork receiver UTXOs = %d, want 0", got)
	}
	if got := len(indexer.AddressUTXOs(newReceiveAddress)); got != 1 {
		t.Fatalf("new active-chain receiver UTXOs = %d, want 1", got)
	}
	if got := len(indexer.snapshot.BlockHashes); got != len(newChain.Blocks) {
		t.Fatalf("indexed active-chain block count = %d, want %d", got, len(newChain.Blocks))
	}
}

func TestExchangeIndexerRecoversFromCorruptPersistedSnapshot(t *testing.T) {
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatalf("create V2 database: %v", err)
	}
	path := filepath.Join(t.TempDir(), "exchange-index.json")
	indexer, err := NewExchangeIndexer(path)
	if err != nil {
		t.Fatalf("create indexer: %v", err)
	}
	if err := indexer.Sync(db.GenesisHash, db.Blocks); err != nil {
		t.Fatalf("initial index sync: %v", err)
	}
	if err := os.WriteFile(path, []byte("{corrupt snapshot"), 0600); err != nil {
		t.Fatalf("corrupt test snapshot: %v", err)
	}

	recovered, err := NewExchangeIndexer(path)
	if err != nil {
		t.Fatalf("open indexer after snapshot corruption: %v", err)
	}
	if err := recovered.Sync(db.GenesisHash, db.Blocks); err != nil {
		t.Fatalf("rebuild index after snapshot corruption: %v", err)
	}
	if len(recovered.snapshot.BlockHashes) != len(db.Blocks) {
		t.Fatalf("recovered block count = %d, want %d", len(recovered.snapshot.BlockHashes), len(db.Blocks))
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("recovered snapshot was not persisted: %v", err)
	}
}

func buildExchangeSpendChain(t *testing.T, timestampOffset int64) (*storage.DatabaseV2, string, string, string) {
	t.Helper()
	genesis, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatalf("create genesis database: %v", err)
	}
	owner, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate spend owner: %v", err)
	}
	receiver, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate receiver: %v", err)
	}
	ownerAddress := wallet.AddressFromPublic(owner.Public)
	receiverAddress := wallet.AddressFromPublic(receiver.Public)

	firstReward, err := monetary.Subsidy(1)
	if err != nil {
		t.Fatalf("calculate first subsidy: %v", err)
	}
	firstCoinbase := utxo.Transaction{
		Version:  1,
		Coinbase: true,
		Outputs:  []utxo.TxOutput{{Value: firstReward, Address: ownerAddress}},
	}
	first, err := utxoblock.NewBlockV2(1, genesis.Blocks[0].Hash, []utxo.Transaction{firstCoinbase}, 2)
	if err != nil {
		t.Fatalf("create first block: %v", err)
	}
	first.Timestamp += timestampOffset
	if err := first.Mine(); err != nil {
		t.Fatalf("mine first block: %v", err)
	}
	firstCoinbaseID, err := firstCoinbase.ID()
	if err != nil {
		t.Fatalf("calculate first coinbase ID: %v", err)
	}

	spend := utxo.Transaction{
		Version: 1,
		Inputs: []utxo.TxInput{{
			PreviousOutPoint: utxo.OutPoint{TxID: firstCoinbaseID, Index: 0},
		}},
		Outputs: []utxo.TxOutput{{Value: firstReward - 1, Address: receiverAddress}},
	}
	if err := spend.SignInput(0, owner.Private); err != nil {
		t.Fatalf("sign real UTXO spend: %v", err)
	}
	spendID, err := spend.ID()
	if err != nil {
		t.Fatalf("calculate spend transaction ID: %v", err)
	}

	secondReward, err := monetary.Subsidy(2)
	if err != nil {
		t.Fatalf("calculate second subsidy: %v", err)
	}
	secondCoinbase := utxo.Transaction{
		Version:  1,
		Coinbase: true,
		Outputs:  []utxo.TxOutput{{Value: secondReward, Address: utxoblock.GenesisWalletAddress}},
	}
	second, err := utxoblock.NewBlockV2(2, first.Hash, []utxo.Transaction{secondCoinbase, spend}, 2)
	if err != nil {
		t.Fatalf("create spend block: %v", err)
	}
	second.Timestamp += timestampOffset
	if err := second.Mine(); err != nil {
		t.Fatalf("mine spend block: %v", err)
	}

	blocks := []utxoblock.BlockV2{genesis.Blocks[0], *first, *second}
	db, err := storage.BuildDatabaseV2FromBlocks(blocks, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("validate real-spend chain: %v", err)
	}
	return db, ownerAddress, receiverAddress, spendID
}

func BenchmarkExchangeIndexerRebuildLargeChain(b *testing.B) {
	const blockCount = 1000
	genesis, err := storage.NewDatabaseV2()
	if err != nil {
		b.Fatalf("create genesis database: %v", err)
	}
	blocks := make([]utxoblock.BlockV2, 1, blockCount+1)
	blocks[0] = genesis.Blocks[0]
	for height := 1; height <= blockCount; height++ {
		reward, err := monetary.Subsidy(height)
		if err != nil {
			b.Fatalf("calculate subsidy at %d: %v", height, err)
		}
		coinbase := utxo.Transaction{
			Version:    1,
			Coinbase:   true,
			ExtraNonce: uint64(height),
			Outputs:    []utxo.TxOutput{{Value: reward, Address: utxoblock.GenesisWalletAddress}},
		}
		previous := blocks[len(blocks)-1]
		block, err := utxoblock.NewBlockV2(uint64(height), previous.Hash, []utxo.Transaction{coinbase}, 2)
		if err != nil {
			b.Fatalf("create block %d: %v", height, err)
		}
		if err := block.Mine(); err != nil {
			b.Fatalf("mine block %d: %v", height, err)
		}
		blocks = append(blocks, *block)
	}
	b.ReportMetric(float64(len(blocks)), "blocks/chain")
	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		path := filepath.Join(b.TempDir(), "exchange-index-"+itoaBenchmark(i)+".json")
		indexer, err := NewExchangeIndexer(path)
		if err != nil {
			b.Fatalf("create indexer: %v", err)
		}
		if err := indexer.Sync(genesis.GenesisHash, blocks); err != nil {
			b.Fatalf("rebuild %d-block index: %v", len(blocks), err)
		}
	}
}

func itoaBenchmark(value int) string {
	const digits = "0123456789"
	if value == 0 {
		return "0"
	}
	var buffer [20]byte
	position := len(buffer)
	for value > 0 {
		position--
		buffer[position] = digits[value%10]
		value /= 10
	}
	return string(buffer[position:])
}
