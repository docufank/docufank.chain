package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/docufank/docufank.chain/internal/p2p_utxo"
	"github.com/docufank/docufank.chain/internal/storage"
)

func runV2MiningAPI(args []string) {
	args, transport, err := parseV2TransportOptions(args)
	if err != nil {
		fmt.Println("Invalid transport options:", err)
		return
	}
	httpAddress := "127.0.0.1:18335"
	databasePath := chainV2File
	p2pAddress := "127.0.0.1:18334"
	if len(args) > 0 && args[0] != "" {
		httpAddress = args[0]
	}
	if len(args) > 1 && args[1] != "" {
		databasePath = args[1]
	}
	if len(args) > 2 && args[2] != "" {
		p2pAddress = args[2]
	}
	if len(args) > 3 && strings.TrimSpace(args[3]) != "" {
		fmt.Println("Use --dns-seed or configure bootstrap peers in serve-v2; positional seed list is not accepted here.")
		return
	}
	host, _, splitErr := net.SplitHostPort(httpAddress)
	if splitErr != nil || !(strings.EqualFold(host, "localhost") || func() bool { ip := net.ParseIP(host); return ip != nil && ip.IsLoopback() }()) {
		fmt.Println("Mining API refuses non-loopback plaintext HTTP. Use a TLS reverse proxy for remote miners.")
		return
	}
	token := os.Getenv("DOCUFANK_MINING_API_TOKEN")
	if len(token) < 32 {
		fmt.Println("Set DOCUFANK_MINING_API_TOKEN to a secret of at least 32 characters.")
		return
	}

	db, _, err := storage.LoadV2Verified(databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		fmt.Println("Cannot load verified V2 database:", err)
		return
	}
	node, err := p2p_utxo.NewNode(db, databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		fmt.Println("Cannot create V2 node:", err)
		return
	}
	defer node.Close()
	if err := configureV2Transport(node, transport); err != nil {
		fmt.Println("P2P transport configuration failed:", err)
		return
	}
	if err := node.Listen(p2pAddress); err != nil {
		fmt.Println("P2P listener failed:", err)
		return
	}
	if err := loadV2BootstrapPeers(node, transport); err != nil {
		fmt.Println("P2P bootstrap failed:", err)
		return
	}

	handler, err := p2p_utxo.NewMiningAPIHandler(node, token)
	if err != nil {
		fmt.Println("Mining API configuration failed:", err)
		return
	}
	server := &http.Server{
		Addr: httpAddress, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 16 << 10,
	}
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.ListenAndServe() }()
	fmt.Println("DOCU V2 Mining API active.")
	fmt.Println("HTTP API :", httpAddress, "(loopback only)")
	fmt.Println("P2P      :", p2pAddress)
	fmt.Println("Database :", databasePath)
	fmt.Println("Network  :", p2p_utxo.NetworkID)
	fmt.Println("Endpoints: GET /health | POST /v1/mining/template | POST /v1/mining/submit")
	fmt.Println("Press Ctrl+C to stop.")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case <-ctx.Done():
	case err := <-serverErr:
		if err != nil && err != http.ErrServerClosed {
			fmt.Println("Mining API server error:", err)
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		fmt.Println("Mining API shutdown:", err)
	}
}
