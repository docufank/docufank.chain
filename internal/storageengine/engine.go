package storageengine

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/cockroachdb/pebble/v2"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

const (
	recordMagic   = "DOCUBLK2"
	headerSize    = 16
	maxBlockSize  = 16 << 20
	blockFileName = "blk00000.dat"
)

var (
	ErrNoGenesis       = errors.New("storage engine has no genesis block")
	ErrAlreadyInit     = errors.New("storage engine already initialized")
	ErrEngineFailed    = errors.New("storage engine requires reopen and recovery")
	ErrInvalidSequence = errors.New("invalid block sequence")
)

type Engine struct {
	mu sync.Mutex

	root      string
	blockPath string
	file      *os.File
	index     *pebble.DB

	height uint64
	hash   string
	hasTip bool

	failed error
	closed bool
}

type recordLocation struct {
	offset int64
	size   uint32
}

func Open(root string) (*Engine, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("storage directory is empty")
	}

	blocksDir := filepath.Join(root, "blocks")
	indexDir := filepath.Join(root, "index")

	if err := os.MkdirAll(blocksDir, 0700); err != nil {
		return nil, fmt.Errorf("create blocks directory: %w", err)
	}
	if err := os.MkdirAll(indexDir, 0700); err != nil {
		return nil, fmt.Errorf("create index directory: %w", err)
	}

	index, err := pebble.Open(indexDir, &pebble.Options{})
	if err != nil {
		return nil, fmt.Errorf("open Pebble index: %w", err)
	}

	blockPath := filepath.Join(blocksDir, blockFileName)
	file, err := os.OpenFile(
		blockPath,
		os.O_CREATE|os.O_RDWR,
		0600,
	)
	if err != nil {
		index.Close()
		return nil, fmt.Errorf("open block file: %w", err)
	}

	e := &Engine{
		root:      root,
		blockPath: blockPath,
		file:      file,
		index:     index,
	}

	if err := e.recover(); err != nil {
		file.Close()
		index.Close()
		return nil, fmt.Errorf("recover storage engine: %w", err)
	}

	return e, nil
}

func (e *Engine) checkUsable() error {
	if e == nil {
		return errors.New("nil storage engine")
	}
	if e.closed {
		return errors.New("storage engine is closed")
	}
	if e.failed != nil {
		return fmt.Errorf("%w: %v", ErrEngineFailed, e.failed)
	}
	return nil
}

func (e *Engine) InitializeGenesis() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.checkUsable(); err != nil {
		return err
	}
	if e.hasTip {
		return ErrAlreadyInit
	}

	genesis, err := utxoblock.GenesisBlockV2()
	if err != nil {
		return fmt.Errorf("construct expected genesis: %w", err)
	}

	if err := utxoblock.ValidateGenesisBlockV2(genesis); err != nil {
		return fmt.Errorf("validate genesis: %w", err)
	}

	return e.appendLocked(*genesis)
}

// AppendBlock stores a block after checking its header, PoW and linkage.
// Transaction consensus and UTXO application are intentionally handled
// by the future chainstate/consensus integration, not by this Stage 1A API.
func (e *Engine) AppendBlock(block utxoblock.BlockV2) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.checkUsable(); err != nil {
		return err
	}
	if !e.hasTip {
		return ErrNoGenesis
	}
	if block.Height != e.height+1 {
		return fmt.Errorf(
			"%w: expected height %d, got %d",
			ErrInvalidSequence,
			e.height+1,
			block.Height,
		)
	}
	if block.PreviousHash != e.hash {
		return fmt.Errorf("%w: previous hash mismatch", ErrInvalidSequence)
	}
	if err := block.ValidateProofOfWork(); err != nil {
		return fmt.Errorf("invalid block proof of work: %w", err)
	}

	return e.appendLocked(block)
}

func (e *Engine) appendLocked(block utxoblock.BlockV2) error {
	payload, err := json.Marshal(block)
	if err != nil {
		return fmt.Errorf("encode block: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxBlockSize {
		return fmt.Errorf("block payload size is invalid: %d", len(payload))
	}

	header := make([]byte, headerSize)
	copy(header[:8], recordMagic)
	binary.BigEndian.PutUint32(header[8:12], uint32(len(payload)))
	binary.BigEndian.PutUint32(header[12:16], crc32.ChecksumIEEE(payload))

	offset, err := e.file.Seek(0, io.SeekEnd)
	if err != nil {
		return fmt.Errorf("seek block file: %w", err)
	}

	record := append(header, payload...)
	if err := writeFull(e.file, record); err != nil {
		e.failed = err
		return fmt.Errorf("append block record; reopen required: %w", err)
	}
	if err := e.file.Sync(); err != nil {
		e.failed = err
		return fmt.Errorf("sync block file; reopen required: %w", err)
	}

	batch := e.index.NewBatch()
	defer batch.Close()

	if err := batch.Set(blockKey(block.Height), encodeLocation(offset, uint32(len(record))), nil); err != nil {
		e.failed = err
		return fmt.Errorf("prepare block index; reopen required: %w", err)
	}
	if err := batch.Set([]byte("meta:tip-height"), encodeUint64(block.Height), nil); err != nil {
		e.failed = err
		return fmt.Errorf("prepare tip height; reopen required: %w", err)
	}
	if err := batch.Set([]byte("meta:tip-hash"), []byte(block.Hash), nil); err != nil {
		e.failed = err
		return fmt.Errorf("prepare tip hash; reopen required: %w", err)
	}
	if block.Height == 0 {
		if err := batch.Set([]byte("meta:genesis-hash"), []byte(block.Hash), nil); err != nil {
			e.failed = err
			return fmt.Errorf("prepare genesis metadata; reopen required: %w", err)
		}
	}

	if err := e.index.Apply(batch, pebble.Sync); err != nil {
		e.failed = err
		return fmt.Errorf("commit block index; reopen required: %w", err)
	}

	e.height = block.Height
	e.hash = block.Hash
	e.hasTip = true

	return nil
}

func (e *Engine) GetBlock(height uint64) (*utxoblock.BlockV2, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.checkUsable(); err != nil {
		return nil, err
	}

	value, closer, err := e.index.Get(blockKey(height))
	if err != nil {
		if errors.Is(err, pebble.ErrNotFound) {
			return nil, os.ErrNotExist
		}
		return nil, fmt.Errorf("read block index: %w", err)
	}
	location, err := decodeLocation(value)
	closeErr := closer.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}

	block, _, err := readRecord(e.file, location.offset)
	if err != nil {
		return nil, fmt.Errorf("read block at height %d: %w", height, err)
	}

	return &block, nil
}

func (e *Engine) Tip() (height uint64, hash string, exists bool, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.checkUsable(); err != nil {
		return 0, "", false, err
	}
	return e.height, e.hash, e.hasTip, nil
}

func (e *Engine) recover() error {
	info, err := e.file.Stat()
	if err != nil {
		return err
	}

	size := info.Size()
	var offset int64
	var expectedHeight uint64
	var previousHash string
	var hasGenesis bool

	batch := e.index.NewBatch()
	defer batch.Close()

	iter, err := e.index.NewIter(&pebble.IterOptions{
		LowerBound: []byte("block:"),
		UpperBound: []byte("block;"),
	})
	if err != nil {
		return err
	}
	for iter.First(); iter.Valid(); iter.Next() {
		if err := batch.Delete(iter.Key(), nil); err != nil {
			iter.Close()
			return err
		}
	}
	iterErr := iter.Error()
	closeErr := iter.Close()
	if iterErr != nil {
		return iterErr
	}
	if closeErr != nil {
		return closeErr
	}

	for offset < size {
		remaining := size - offset
		if remaining < headerSize {
			if err := e.file.Truncate(offset); err != nil {
				return fmt.Errorf("truncate incomplete block header: %w", err)
			}
			break
		}

		block, recordSize, err := readRecord(e.file, offset)
		if err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
				if err := e.file.Truncate(offset); err != nil {
					return fmt.Errorf("truncate incomplete block record: %w", err)
				}
				break
			}
			return fmt.Errorf("corrupt block record at offset %d: %w", offset, err)
		}

		if !hasGenesis {
			if block.Height != 0 {
				return errors.New("first stored block is not genesis")
			}
			if err := utxoblock.ValidateGenesisBlockV2(&block); err != nil {
				return fmt.Errorf("invalid stored genesis: %w", err)
			}
			hasGenesis = true
		} else {
			if block.Height != expectedHeight {
				return fmt.Errorf("unexpected block height %d, expected %d", block.Height, expectedHeight)
			}
			if block.PreviousHash != previousHash {
				return fmt.Errorf("previous hash mismatch at height %d", block.Height)
			}
			if err := block.ValidateProofOfWork(); err != nil {
				return fmt.Errorf("invalid stored block at height %d: %w", block.Height, err)
			}
		}

		if err := batch.Set(
			blockKey(block.Height),
			encodeLocation(offset, recordSize),
			nil,
		); err != nil {
			return err
		}

		previousHash = block.Hash
		expectedHeight = block.Height + 1
		offset += int64(recordSize)
	}

	if hasGenesis {
		if err := batch.Set([]byte("meta:tip-height"), encodeUint64(expectedHeight-1), nil); err != nil {
			return err
		}
		if err := batch.Set([]byte("meta:tip-hash"), []byte(previousHash), nil); err != nil {
			return err
		}
		if err := batch.Set([]byte("meta:genesis-hash"), []byte(utxoblock.GenesisWalletAddress), nil); err != nil {
			return err
		}
	} else {
		if err := batch.Delete([]byte("meta:tip-height"), nil); err != nil {
			return err
		}
		if err := batch.Delete([]byte("meta:tip-hash"), nil); err != nil {
			return err
		}
		if err := batch.Delete([]byte("meta:genesis-hash"), nil); err != nil {
			return err
		}
	}

	if err := e.index.Apply(batch, pebble.Sync); err != nil {
		return fmt.Errorf("rebuild Pebble index: %w", err)
	}

	if hasGenesis {
		e.hasTip = true
		e.height = expectedHeight - 1
		e.hash = previousHash
	}
	return e.file.Sync()
}

func readRecord(file *os.File, offset int64) (utxoblock.BlockV2, uint32, error) {
	var block utxoblock.BlockV2

	header := make([]byte, headerSize)
	n, err := file.ReadAt(header, offset)
	if err != nil {
		if errors.Is(err, io.EOF) && n < headerSize {
			return block, 0, io.ErrUnexpectedEOF
		}
		return block, 0, err
	}

	if string(header[:8]) != recordMagic {
		return block, 0, errors.New("invalid block record magic")
	}

	payloadSize := binary.BigEndian.Uint32(header[8:12])
	if payloadSize == 0 || payloadSize > maxBlockSize {
		return block, 0, fmt.Errorf("invalid block payload size: %d", payloadSize)
	}

	payload := make([]byte, payloadSize)
	n, err = file.ReadAt(payload, offset+headerSize)
	if err != nil {
		if errors.Is(err, io.EOF) && n < len(payload) {
			return block, 0, io.ErrUnexpectedEOF
		}
		return block, 0, err
	}

	expectedCRC := binary.BigEndian.Uint32(header[12:16])
	if crc32.ChecksumIEEE(payload) != expectedCRC {
		return block, 0, errors.New("block record checksum mismatch")
	}

	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&block); err != nil {
		return block, 0, fmt.Errorf("decode block: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return block, 0, errors.New("unexpected trailing block data")
	}

	totalSize := uint32(headerSize) + payloadSize
	return block, totalSize, nil
}

func writeFull(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

func blockKey(height uint64) []byte {
	key := make([]byte, 14)
	copy(key[:6], []byte("block:"))
	binary.BigEndian.PutUint64(key[6:], height)
	return key
}

func encodeUint64(value uint64) []byte {
	out := make([]byte, 8)
	binary.BigEndian.PutUint64(out, value)
	return out
}

func encodeLocation(offset int64, size uint32) []byte {
	out := make([]byte, 12)
	binary.BigEndian.PutUint64(out[:8], uint64(offset))
	binary.BigEndian.PutUint32(out[8:], size)
	return out
}

func decodeLocation(data []byte) (recordLocation, error) {
	if len(data) != 12 {
		return recordLocation{}, errors.New("invalid block index value")
	}
	return recordLocation{
		offset: int64(binary.BigEndian.Uint64(data[:8])),
		size:   binary.BigEndian.Uint32(data[8:]),
	}, nil
}

func (e *Engine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.closed {
		return nil
	}
	e.closed = true

	var first error
	if e.file != nil {
		first = e.file.Close()
	}
	if e.index != nil {
		if err := e.index.Close(); first == nil {
			first = err
		}
	}
	return first
}
