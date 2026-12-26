import { useEffect, useState } from "react";
import { GetDashboard } from "../wailsjs/go/main/App";
import "./App.css";

type Page =
  | "Overview"
  | "Wallet"
  | "Send"
  | "Receive"
  | "Transactions"
  | "Mining"
  | "Network";

interface Dashboard {
  appName: string;
  version: string;
  network: string;
  nodeStatus: string;
  walletStatus: string;
  dataDirectory: string;
  databasePath: string;
  chainStatus: string;
  balance: string;
  blockHeight: number;
  blockCount: number;
  tipHash: string;
  totalIssued: string;
  utxoCount: number;
  lastError: string;
}

const menu: { page: Page; icon: string }[] = [
  { page: "Overview", icon: "▦" },
  { page: "Wallet", icon: "◈" },
  { page: "Send", icon: "↗" },
  { page: "Receive", icon: "↙" },
  { page: "Transactions", icon: "◷" },
  { page: "Mining", icon: "⛏" },
  { page: "Network", icon: "◎" },
];

function App() {
  const [page, setPage] = useState<Page>("Overview");
  const [dashboard, setDashboard] = useState<Dashboard | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);

  async function loadDashboard(showLoading = true) {
    if (showLoading) setLoading(true);
    setRefreshing(true);
    setError("");

    try {
      const result = await GetDashboard();
      setDashboard(result as Dashboard);
    } catch (err) {
      setError(String(err));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }

  useEffect(() => {
    void loadDashboard();

    const timer = window.setInterval(() => {
      void loadDashboard(false);
    }, 15000);

    return () => window.clearInterval(timer);
  }, []);

  const value = dashboard;

  function pageTitle() {
    return page;
  }

  function statusClass(text: string) {
    const value = text.toLowerCase();

    if (
      value.includes("error") ||
      value.includes("gagal") ||
      value.includes("tidak valid") ||
      value.includes("tidak tersedia")
    ) return "status-bad";

    if (
      value.includes("valid") ||
      value.includes("berhasil") ||
      value.includes("running")
    ) return "status-good";

    return "status-wait";
  }

  function Overview() {
    return (
      <>
        <section className="welcome-panel">
          <div className="welcome-copy">
            <span className="eyebrow">DOCUFANK DESKTOP</span>
            <h2>Welcome to docufank</h2>
            <p>
              Your independent digital currency network.
              Manage your wallet and connect to the blockchain.
            </p>
            <div className="welcome-tags">
              <span>Independent blockchain</span>
              <span>UTXO architecture</span>
              <span>docufank-v2</span>
            </div>
          </div>
          <div className="coin-art">D</div>
        </section>

        <section className="stats-grid">
          <div className="stat-card">
            <span className="stat-label">WALLET BALANCE</span>
            <h2>{value?.balance || "Belum tersedia"}</h2>
            <span className="stat-note">
              Wallet V2 belum dibuka
            </span>
          </div>

          <div className="stat-card">
            <span className="stat-label">BLOCK HEIGHT</span>
            <h2>{value?.blockHeight?.toLocaleString() ?? "—"}</h2>
            <span className="stat-note">
              {value?.blockCount ?? 0} blok tercatat
            </span>
          </div>

          <div className="stat-card">
            <span className="stat-label">NETWORK</span>
            <h2 className="small-value">{value?.network || "docufank-v2"}</h2>
            <span className="stat-note">
              {value?.chainStatus || "Belum diperiksa"}
            </span>
          </div>
        </section>

        <section className="content-grid">
          <div className="panel">
            <div className="panel-heading">
              <h3>Quick Actions</h3>
              <span>Wallet tools</span>
            </div>

            <div className="actions-grid">
              <button className="action-button" onClick={() => setPage("Wallet")}>
                <span>＋</span>
                Create / Open Wallet
              </button>

              <button className="action-button" onClick={() => setPage("Send")} disabled>
                <span>↗</span>
                Send DOCU
              </button>

              <button className="action-button" onClick={() => setPage("Receive")}>
                <span>↙</span>
                Receive DOCU
              </button>

              <button className="action-button" onClick={() => setPage("Mining")} disabled>
                <span>⛏</span>
                Start Mining
              </button>
            </div>

            <p className="notice">
              Wallet V2 sedang dalam tahap integrasi. Pengiriman DOCU
              dan mining akan diaktifkan setelah transaksi dan konsensus
              UTXO terhubung sepenuhnya.
            </p>
          </div>

          <div className="panel">
            <div className="panel-heading">
              <h3>System Status</h3>
              <span className="status-wait">Development</span>
            </div>

            <div className="status-row">
              <span>Desktop application</span>
              <strong className="status-good">Running</strong>
            </div>

            <div className="status-row">
              <span>V2 database</span>
              <strong className={statusClass(value?.nodeStatus || "")}>
                {value?.nodeStatus || "Memeriksa"}
              </strong>
            </div>

            <div className="status-row">
              <span>Wallet</span>
              <strong>{value?.walletStatus || "Belum dibuka"}</strong>
            </div>

            <div className="status-row">
              <span>P2P node</span>
              <strong className="status-wait">Belum terhubung</strong>
            </div>
          </div>
        </section>

        <section className="panel data-panel">
          <div className="panel-heading">
            <h3>Blockchain Data</h3>
            <span>V2 database inspection</span>
          </div>

          <div className="data-grid">
            <DataItem label="Total issued" value={value?.totalIssued || "Belum tersedia"} />
            <DataItem label="UTXO count" value={String(value?.utxoCount ?? 0)} />
            <DataItem label="Block count" value={String(value?.blockCount ?? 0)} />
            <DataItem label="Chain status" value={value?.chainStatus || "Belum diperiksa"} />
          </div>

          <div className="data-path">
            <span>Tip hash</span>
            <code>{value?.tipHash || "Belum tersedia"}</code>
          </div>
        </section>

        <section className="panel data-panel">
          <div className="panel-heading">
            <h3>Application Data</h3>
            <span>Local storage</span>
          </div>

          <div className="data-path">
            <span>Data directory</span>
            <code>{value?.dataDirectory || "Unavailable"}</code>
          </div>

          <div className="data-path">
            <span>Database path</span>
            <code>{value?.databasePath || "Unavailable"}</code>
          </div>

          <div className="data-path">
            <span>Application version</span>
            <code>{value?.version || "0.1.0-dev"}</code>
          </div>
        </section>
      </>
    );
  }

  function WalletPage() {
    return (
      <section className="panel page-panel">
        <PageHeading title="Wallet" subtitle="Manage your DOCU wallet and addresses." />
        <div className="empty-state">
          <div className="empty-icon">◈</div>
          <h2>Wallet V2 integration</h2>
          <p>
            Wallet belum terhubung ke UTXO V2. Wallet legacy tidak akan
            digunakan untuk membaca saldo blockchain V2.
          </p>
          <span className="feature-lock">Wallet engine integration pending</span>
        </div>
        <div className="info-card">
          <h3>Wallet security</h3>
          <p>
            Wallet desktop akan menggunakan file terenkripsi AES-256-GCM.
            Password tidak disimpan oleh aplikasi. Private key tidak akan
            dikirim ke node atau jaringan.
          </p>
        </div>
      </section>
    );
  }

  function SendPage() {
    return (
      <section className="panel page-panel">
        <PageHeading title="Send DOCU" subtitle="Transfer DOCU to another wallet." />
        <div className="empty-state">
          <div className="empty-icon">↗</div>
          <h2>Transaction engine belum tersedia</h2>
          <p>
            Pengiriman belum diaktifkan. Aplikasi harus terlebih dahulu
            mendukung pemilihan UTXO, validasi input dan output, fee,
            penandatanganan, serta broadcast transaksi V2.
          </p>
          <span className="feature-lock">Sending disabled for safety</span>
        </div>
      </section>
    );
  }

  function ReceivePage() {
    return (
      <section className="panel page-panel">
        <PageHeading title="Receive DOCU" subtitle="Receive DOCU into your wallet." />
        <div className="empty-state">
          <div className="empty-icon">↙</div>
          <h2>Receive address belum tersedia</h2>
          <p>
            Buka atau buat wallet V2 terlebih dahulu. Alamat penerimaan
            akan ditampilkan setelah format alamat dan derivasi kunci
            wallet V2 dikonfirmasi.
          </p>
          <button className="primary-button" onClick={() => setPage("Wallet")}>
            Open Wallet
          </button>
        </div>
      </section>
    );
  }

  function TransactionsPage() {
    return (
      <section className="panel page-panel">
        <PageHeading title="Transactions" subtitle="Your on-chain transaction history." />
        <div className="empty-state">
          <div className="empty-icon">◷</div>
          <h2>Transaction indexer belum tersedia</h2>
          <p>
            Riwayat transaksi akan diambil dari UTXO V2 dan wallet yang
            sedang dibuka. Data transaksi dari chain legacy tidak akan
            dicampur ke dalam riwayat V2.
          </p>
        </div>
      </section>
    );
  }

  function MiningPage() {
    return (
      <section className="panel page-panel">
        <PageHeading title="Mining" subtitle="Participate in the docufank network." />
        <div className="empty-state">
          <div className="empty-icon">⛏</div>
          <h2>Mining engine belum terhubung</h2>
          <p>
            Mining baru dapat diaktifkan setelah V2 block template,
            difficulty rule, coinbase transaction, proof-of-work target,
            dan block submission terintegrasi.
          </p>
          <span className="feature-lock">Mining disabled for safety</span>
        </div>
        <div className="info-card">
          <h3>DOCU monetary policy</h3>
          <div className="data-grid">
            <DataItem label="Maximum supply" value="21,000,000 DOCU" />
            <DataItem label="Genesis allocation" value="7,000,000 DOCU" />
            <DataItem label="Mining allocation" value="14,000,000 DOCU" />
            <DataItem label="Halving interval" value="210,000 blocks" />
          </div>
        </div>
      </section>
    );
  }

  function NetworkPage() {
    return (
      <section className="panel page-panel">
        <PageHeading title="Network" subtitle="Blockchain database and peer connectivity." />

        <div className="network-cards">
          <div className="network-card">
            <span>NETWORK ID</span>
            <strong>{value?.network || "docufank-v2"}</strong>
          </div>
          <div className="network-card">
            <span>DATABASE</span>
            <strong className={statusClass(value?.chainStatus || "")}>
              {value?.chainStatus || "Not checked"}
            </strong>
          </div>
          <div className="network-card">
            <span>P2P CONNECTION</span>
            <strong className="status-wait">Not connected</strong>
          </div>
          <div className="network-card">
            <span>BLOCK HEIGHT</span>
            <strong>{value?.blockHeight ?? 0}</strong>
          </div>
        </div>

        <div className="info-card">
          <h3>Chain database</h3>
          <div className="data-path">
            <span>Database file</span>
            <code>{value?.databasePath || "Unavailable"}</code>
          </div>
          <div className="data-path">
            <span>Tip hash</span>
            <code>{value?.tipHash || "Unavailable"}</code>
          </div>
          <div className="data-path">
            <span>UTXO entries</span>
            <code>{value?.utxoCount ?? 0}</code>
          </div>
        </div>

        <div className="notice-box">
          Database valid tidak berarti node sudah tersambung ke peer.
          P2P V2 masih memerlukan implementasi dan konfigurasi jaringan.
        </div>
      </section>
    );
  }

  function renderPage() {
    switch (page) {
      case "Wallet": return <WalletPage />;
      case "Send": return <SendPage />;
      case "Receive": return <ReceivePage />;
      case "Transactions": return <TransactionsPage />;
      case "Mining": return <MiningPage />;
      case "Network": return <NetworkPage />;
      default: return <Overview />;
    }
  }

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <div className="brand">
          <div className="brand-logo">D</div>
          <div>
            <h2>docufank</h2>
            <span>Digital Currency</span>
          </div>
        </div>

        <div className="nav-label">MENU UTAMA</div>

        <nav>
          {menu.map((item) => (
            <button
              key={item.page}
              className={`nav-item ${page === item.page ? "active" : ""}`}
              onClick={() => setPage(item.page)}
            >
              <span className="nav-icon">{item.icon}</span>
              {item.page}
            </button>
          ))}
        </nav>

        <div className="sidebar-bottom">
          <div className="network-indicator">
            <span className="status-dot offline" />
            Node belum terhubung
          </div>
          <div className="version">Version {value?.version || "development"}</div>
        </div>
      </aside>

      <main className="main-content">
        <header className="topbar">
          <div>
            <span className="breadcrumb">docufank /</span>
            <h1>{pageTitle()}</h1>
          </div>
          <button
            className="refresh-button"
            onClick={() => void loadDashboard()}
            disabled={refreshing}
          >
            {refreshing ? "↻ Refreshing..." : "↻ Refresh"}
          </button>
        </header>

        {error && <div className="error-box">{error}</div>}

        {loading && !value ? (
          <div className="loading">Memuat dashboard...</div>
        ) : (
          renderPage()
        )}

        {value?.lastError && (
          <div className="error-box">
            <strong>Database notice:</strong> {value.lastError}
          </div>
        )}

        <footer>docufank © 2026 · Independent blockchain project</footer>
      </main>
    </div>
  );
}

function PageHeading({ title, subtitle }: { title: string; subtitle: string }) {
  return (
    <div className="page-heading">
      <div>
        <h2>{title}</h2>
        <p>{subtitle}</p>
      </div>
      <span className="development-badge">DEVELOPMENT</span>
    </div>
  );
}

function DataItem({ label, value }: { label: string; value: string }) {
  return (
    <div className="data-item">
      <span>{label}</span>
      <strong>{value}</strong>
    </div>
  );
}

export default App;

