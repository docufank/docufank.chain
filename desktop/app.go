package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/docufank/docufank.chain/internal/storage"
)

const (
	appName      = "docufank"
	appVersion   = "0.1.0-dev"
	networkName  = "docufank-v2"
	databaseFile = "chain-v2.json"
)

type App struct {
	mu sync.Mutex

	dataDir      string
	databasePath string
	startupError string

	cache        Dashboard
	cacheModTime time.Time
	cacheReady   bool
}

type Dashboard struct {
	AppName       string `json:"appName"`
	Version       string `json:"version"`
	Network       string `json:"network"`
	NodeStatus    string `json:"nodeStatus"`
	WalletStatus  string `json:"walletStatus"`
	DataDirectory string `json:"dataDirectory"`
	DatabasePath  string `json:"databasePath"`
	ChainStatus   string `json:"chainStatus"`
	Balance       string `json:"balance"`
	BlockHeight   uint64 `json:"blockHeight"`
	BlockCount    int    `json:"blockCount"`
	TipHash       string `json:"tipHash"`
	TotalIssued   string `json:"totalIssued"`
	UTXOCount     int    `json:"utxoCount"`
	LastError     string `json:"lastError"`
}

func NewApp() *App {
	return &App{}
}

func (a *App) startup() {
	base := os.Getenv("LOCALAPPDATA")

	if base == "" {
		var err error
		base, err = os.UserConfigDir()
		if err != nil {
			a.startupError = err.Error()
			return
		}
	}

	a.dataDir = filepath.Join(base, appName)

	if err := os.MkdirAll(a.dataDir, 0700); err != nil {
		a.startupError = err.Error()
		return
	}

	a.databasePath = filepath.Join(a.dataDir, databaseFile)
}

func (a *App) GetDashboard() Dashboard {
	a.mu.Lock()
	defer a.mu.Unlock()

	d := Dashboard{
		AppName:       appName,
		Version:       appVersion,
		Network:       networkName,
		WalletStatus:  "Belum ada wallet yang dibuka",
		DataDirectory: a.dataDir,
		DatabasePath:  a.databasePath,
		Balance:       "Belum tersedia",
		ChainStatus:   "Belum diperiksa",
	}

	if a.startupError != "" {
		d.NodeStatus = "Gagal menyiapkan direktori data"
		d.ChainStatus = "Tidak tersedia"
		d.LastError = a.startupError
		return d
	}

	if a.databasePath == "" {
		d.NodeStatus = "Direktori data belum siap"
		d.ChainStatus = "Tidak tersedia"
		return d
	}

	info, err := os.Stat(a.databasePath)
	if err != nil {
		if os.IsNotExist(err) {
			d.NodeStatus = "Menunggu database V2"
			d.ChainStatus = "Belum diinisialisasi"
			d.LastError = "Database V2 belum ditemukan. Desktop belum membuat genesis atau mengubah chain secara otomatis."
			return d
		}

		d.NodeStatus = "Gagal membaca database"
		d.ChainStatus = "Error"
		d.LastError = err.Error()
		return d
	}

	if a.cacheReady && info.ModTime().Equal(a.cacheModTime) {
		return a.cache
	}

	db, err := storage.LoadV2(a.databasePath)
	if err != nil {
		d.NodeStatus = "Database V2 gagal dimuat"
		d.ChainStatus = "Error"
		d.LastError = err.Error()
		a.cache = d
		a.cacheModTime = info.ModTime()
		a.cacheReady = true
		return d
	}

	if err := db.Validate(); err != nil {
		d.NodeStatus = "Database V2 tidak valid"
		d.ChainStatus = "Validasi gagal"
		d.LastError = err.Error()
		a.cache = d
		a.cacheModTime = info.ModTime()
		a.cacheReady = true
		return d
	}

	d.NodeStatus = "Database V2 berhasil dimuat"
	d.ChainStatus = "Struktur database valid"
	d.BlockCount = len(db.Blocks)
	d.TotalIssued = fmt.Sprintf("%d duf", db.TotalIssued)
	d.UTXOCount = len(db.UTXOs)

	if len(db.Blocks) > 0 {
		tip := db.Blocks[len(db.Blocks)-1]
		d.BlockHeight = tip.Height
		d.TipHash = tip.Hash
	}

	a.cache = d
	a.cacheModTime = info.ModTime()
	a.cacheReady = true

	return d
}

func (a *App) GetDataDirectory() string {
	return a.dataDir
}

func (a *App) OpenDataDirectory() error {
	if a.dataDir == "" {
		return fmt.Errorf("direktori data belum siap")
	}

	return os.MkdirAll(a.dataDir, 0700)
}
