# docufank Protocol V3
## Hybrid Layer 1: Native UTXO + EVM

Status: DRAFT
Protocol: docufank V3
Project: docufank
Module: github.com/docufank/docufank.chain

---

## 1. Tujuan

docufank V3 adalah pengembangan blockchain Layer 1 independen dengan dua
lingkungan transaksi yang berjalan dalam satu jaringan dan satu konsensus:

1. Native UTXO untuk transaksi DOCU.
2. EVM untuk smart contract dan kompatibilitas aplikasi Ethereum.

Keduanya harus tunduk pada satu aturan validasi blok dan satu mekanisme
finalisasi melalui Proof of Work.

V3 tidak boleh mengubah data, genesis, aturan moneter, maupun perilaku
protokol V2.

## 2. Prinsip kompatibilitas

- V2 dan V3 adalah versi protokol yang berbeda.
- Genesis V2 tidak boleh diubah.
- Database V2 tidak boleh otomatis dikonversi atau ditimpa.
- Format wallet native V2 tetap dipertahankan.
- Perubahan konsensus harus memiliki pengujian tersendiri.
- V3 memiliki genesis, identitas jaringan, format blok, dan aturan validasi
  tersendiri.
- Node harus menolak blok yang tidak sesuai dengan versi protokolnya.

## 3. Parameter moneter V3

Satuan terkecil DOCU adalah DUF.

| Parameter | Nilai |
|---|---:|
| Maximum supply | 21.000.000 DOCU |
| Genesis allocation | 0 DOCU |
| Founder mining allocation cap | 7.000.000 DOCU |
| Public mining allocation cap | 14.000.000 DOCU |
| Initial block subsidy | 50 DOCU |
| Halving interval | 210.000 blok |
| Genesis mining reward | 0 DOCU |

Semua nilai moneter disimpan sebagai integer DUF.
Floating-point tidak boleh digunakan untuk perhitungan konsensus.

### 3.1 Founder mining address

Alamat founder yang telah ditetapkan:

df19ae828a3ae5cfa28ec9db63d9048fadd9fd1916f

Batas akumulasi penerbitan melalui alamat tersebut adalah 7.000.000 DOCU.

Genesis V3 tidak memberikan alokasi awal kepada alamat founder.

Founder memperoleh DOCU melalui mining sesuai aturan konsensus.

### 3.2 Public mining

Semua alamat coinbase selain alamat founder termasuk kategori public mining.

Batas akumulasi penerbitan public mining adalah 14.000.000 DOCU.

Miner publik menerima reward ke alamat payout yang ditentukan pada
coinbase miliknya sendiri.

Reward miner publik tidak boleh dialihkan otomatis ke alamat founder.

### 3.3 Klasifikasi reward

Klasifikasi founder/public ditentukan berdasarkan alamat payout coinbase,
bukan identitas orang atau perangkat yang melakukan mining.

Konsensus blockchain tidak dapat membuktikan identitas dunia nyata
pemilik alamat.

Setiap coinbase V3 harus memiliki satu alamat payout untuk klasifikasi
pool reward. Coinbase dengan payout ke beberapa alamat berbeda ditolak
pada aturan awal V3.

### 3.4 Subsidy dan halving

Subsidy nominal dihitung berdasarkan tinggi blok:

- Sebelum halving pertama: 50 DOCU.
- Setiap 210.000 blok: subsidy dibagi dua.
- Pembagian dilakukan menggunakan integer DUF.
- Subsidy menjadi nol setelah hasil pembagian integer mencapai nol.

Rumus:

    subsidy(height) = 50 DOCU >> floor(height / 210000)

Genesis tidak menghasilkan subsidy.

### 3.5 Batas penerbitan

Penerbitan baru tidak boleh melebihi:

    founderIssued <= 7,000,000 DOCU
    publicIssued  <= 14,000,000 DOCU
    totalIssued   <= 21,000,000 DOCU

Subsidy suatu blok dibatasi oleh sisa alokasi pool yang sesuai dengan
alamat payout coinbase.

Jika sisa alokasi pool lebih kecil daripada subsidy nominal, subsidy
dibatasi sebesar sisa alokasi tersebut.

Jika alokasi pool habis, subsidy untuk pool tersebut menjadi nol.
Pool lainnya tetap dapat digunakan selama masih memiliki alokasi.

Total issuance harus diverifikasi ulang saat replay blockchain.
Node tidak boleh mempercayai angka issuance yang hanya berasal dari
metadata database.

### 3.6 Transaction fees

Biaya transaksi bukan penerbitan baru.

Biaya transaksi diberikan kepada miner yang menemukan blok.

Aturan encoding dan pemisahan komponen subsidy dan fee pada coinbase
harus ditetapkan sebelum implementasi konsensus V3.

Implementasi tidak boleh menghitung fee sebagai penerbitan DOCU baru
atau mengizinkan coinbase menciptakan nilai melebihi batas reward dan fee.

## 4. Native UTXO

Native UTXO merupakan sistem kepemilikan utama DOCU.

Aturan dasar:

- Setiap output memiliki nilai dalam DUF.
- Setiap input harus merujuk UTXO yang belum dibelanjakan.
- Input harus memiliki bukti otorisasi yang valid.
- Nilai input harus mencukupi nilai output dan fee.
- UTXO tidak boleh dibelanjakan dua kali.
- Validasi transaksi dilakukan secara deterministik.
- Perubahan UTXO dalam satu blok diterapkan secara atomik.
- Native wallet V2 tidak boleh diubah secara diam-diam.

Format transaksi V3 harus memiliki versioning dan canonical encoding
tersendiri. Transaction ID tidak boleh bergantung pada encoding JSON
yang tidak dijamin canonical.

## 5. Proof of Work

V3 menggunakan Proof of Work sebagai mekanisme konsensus.

PoW V3 harus memiliki:

- Target hash numerik.
- Validasi hash terhadap target.
- Nonce.
- Timestamp.
- Difficulty bits atau representasi target yang canonical.
- Perhitungan cumulative chain work.
- Aturan pemilihan chain dengan total work terbesar.
- Aturan retarget difficulty.
- Validasi timestamp.
- Validasi batas ukuran blok.
- Validasi seluruh transaksi sebelum blok diterima.

Implementasi PoW V2 yang menggunakan prefix nol hexadecimal tidak boleh
diubah menjadi implementasi V3 secara diam-diam.

Algoritma hash, target waktu blok, interval retarget, batas timestamp,
dan encoding difficulty V3 masih harus diputuskan sebelum coding.

## 6. Hybrid UTXO + EVM

Native UTXO dan EVM merupakan dua execution environment dalam satu
blockchain docufank V3.

Keduanya bukan dua blockchain independen.

### 6.1 Native execution

Native execution bertanggung jawab atas:

- DOCU UTXO.
- Native transaction.
- Coinbase.
- Fee native.
- UTXO validation.
- Native state transition.

### 6.2 EVM execution

EVM execution bertanggung jawab atas:

- EVM account.
- Smart contract.
- Contract storage.
- Contract execution.
- EVM transaction.
- Gas accounting.
- EVM receipt dan log.
- EVM state root.

EVM harus mengikuti perilaku kompatibel Ethereum yang ditetapkan
oleh spesifikasi V3.

### 6.3 Satu konsensus

Satu blok V3 harus memuat atau mengikat seluruh data yang diperlukan
untuk memverifikasi native execution dan EVM execution.

Blok tidak boleh diterima apabila salah satu execution environment
menghasilkan state transition yang tidak valid.

Validasi blok harus deterministik pada seluruh node.

### 6.4 DOCU pada EVM

DOCU pada EVM tidak boleh menjadi penerbitan baru yang terpisah dari
supply native DOCU.

Representasi DOCU di EVM harus didukung oleh DOCU native yang dikunci
pada mekanisme escrow yang diverifikasi konsensus.

Aturan dasar:

- Native DOCU dikunci sebelum representasi EVM diterbitkan.
- Jumlah representasi EVM tidak boleh melebihi jumlah DOCU yang terkunci.
- Penarikan dari EVM harus membakar representasi EVM terlebih dahulu.
- Native DOCU hanya dapat dibuka setelah burn tervalidasi.
- Deposit dan withdrawal harus dapat diverifikasi melalui replay.
- Kegagalan salah satu sisi transisi harus membatalkan keseluruhan
  transisi blok.

Bridge eksternal yang tidak diverifikasi konsensus tidak boleh menjadi
sumber penerbitan DOCU.

### 6.5 Gas

Setiap transaksi EVM harus mengikuti aturan gas.

Gas fee harus memiliki aturan pembayaran yang jelas dan tidak boleh
menciptakan DOCU baru.

Sumber saldo DOCU untuk membayar gas harus berasal dari mekanisme
representasi DOCU yang didukung oleh escrow native.

### 6.6 Execution ordering

Urutan eksekusi transaksi native, deposit, EVM, burn, dan withdrawal
harus ditetapkan secara eksplisit.

Urutan tersebut harus identik pada semua node dan digunakan kembali
ketika melakukan replay blok.

Tidak boleh ada dua transaksi yang membelanjakan saldo yang sama
melalui native UTXO dan EVM account secara bersamaan.

## 7. EVM account dan native wallet

Native wallet saat ini menggunakan format alamat df1 dan kriptografi
Ed25519.

Alamat EVM menggunakan format 0x dan mekanisme tanda tangan
yang kompatibel dengan Ethereum.

Keduanya adalah identitas kriptografi berbeda.

Private key native tidak boleh diasumsikan menghasilkan alamat EVM
yang sama.

Integrasi wallet harus mempertahankan keamanan private key dan tidak
boleh mengirim private key ke RPC node.

## 8. P2P network

Node V3 harus dapat:

- Menemukan peer.
- Melakukan handshake versi protokol.
- Memverifikasi identitas jaringan.
- Mengumumkan transaksi.
- Mengumumkan blok.
- Meminta blok yang belum dimiliki.
- Memverifikasi blok secara independen.
- Menangani chain reorganization.
- Menghindari peer dengan data invalid.
- Membatasi ukuran pesan dan resource jaringan.

Node V2 tidak boleh menerima blok V3 sebagai blok V2.

Parameter peer discovery, transport, handshake, dan message encoding
masih harus ditetapkan.

## 9. RPC

RPC V3 harus menyediakan antarmuka untuk:

- Informasi chain.
- Informasi blok.
- Informasi transaksi native.
- Informasi UTXO.
- Informasi mining.
- Informasi node dan peer.
- EVM JSON-RPC.
- Chain ID.
- Account dan balance EVM.
- Contract call.
- Contract transaction.
- Transaction receipt.
- Event logs.

RPC publik harus memiliki pembatasan akses dan proteksi resource.

## 10. Storage dan replay

V3 harus memiliki format penyimpanan yang dapat dibedakan secara
eksplisit dari V2.

Database V3 minimal harus menyimpan atau dapat membangun kembali:

- Network identity.
- Genesis hash.
- Block headers.
- Block bodies.
- Native UTXO state.
- EVM state.
- Transaction indexes.
- Receipt dan logs.
- Issuance accounting.
- Cumulative chain work.

State harus dapat diverifikasi melalui replay blok dari genesis.

Data V2 tidak boleh ditimpa saat database V3 dibuat.

## 11. Chain identity

V3 membutuhkan identitas terpisah untuk:

- Mainnet.
- Testnet.
- Development network.

Chain ID EVM harus unik dan tidak boleh berubah setelah jaringan
ditetapkan.

Genesis hash harus menjadi identitas kriptografi jaringan.

Nilai chain ID, genesis timestamp, genesis nonce, genesis difficulty,
dan genesis hash belum ditetapkan dalam draft ini.

## 12. Security requirements

- Semua perhitungan konsensus harus deterministik.
- Integer overflow harus ditolak.
- Malformed transaction harus ditolak.
- Replay attack antarjaringan harus dicegah.
- Signature harus diverifikasi.
- Duplicate transaction dan double spend harus ditangani.
- State transition harus atomik.
- EVM execution harus dibatasi oleh gas.
- RPC harus memvalidasi input.
- P2P harus membatasi ukuran pesan dan jumlah resource.
- Chain reorganization harus mengikuti cumulative work.
- Genesis dan network identity harus diverifikasi.

## 13. Pengujian wajib

Sebelum V3 digunakan pada testnet publik, pengujian minimal harus
mencakup:

1. Genesis V3 deterministik.
2. Genesis V2 tetap valid.
3. Subsidy 50 DOCU.
4. Halving pada batas 210.000 blok.
5. Founder allocation cap.
6. Public allocation cap.
7. Maximum supply.
8. Coinbase dan fee accounting.
9. Native UTXO transaction.
10. Double-spend rejection.
11. Invalid signature rejection.
12. PoW target validation.
13. Difficulty retarget.
14. Cumulative chain work.
15. Block replay.
16. Storage recovery.
17. EVM transaction execution.
18. EVM gas accounting.
19. Escrow deposit dan mint.
20. EVM burn dan native withdrawal.
21. Atomic state transition.
22. P2P synchronization.
23. Chain reorganization.
24. RPC compatibility.

## 14. Implementasi bertahap

Urutan implementasi yang disarankan:

Phase 0: Finalisasi spesifikasi dan parameter konsensus.
Phase 1: Native UTXO V3.
Phase 2: PoW V3 dan chain selection.
Phase 3: V3 storage dan replay.
Phase 4: P2P full node.
Phase 5: EVM execution.
Phase 6: EVM JSON-RPC.
Phase 7: Wallet, explorer, dan SDK.
Phase 8: Public testnet.
Phase 9: Security review dan mainnet preparation.
Phase 10: Pengajuan integrasi wallet pihak ketiga.

## 15. Parameter yang belum boleh ditebak

Sebelum implementasi final, parameter berikut harus disepakati:

- PoW hash algorithm.
- Target block time.
- Difficulty retarget interval.
- Difficulty adjustment formula.
- Maximum block weight/size.
- Timestamp validation window.
- EVM chain ID.
- EVM hardfork compatibility target.
- EVM transaction ordering.
- Native/EVM atomic transition format.
- Coinbase subsidy/fee output encoding.
- P2P transport dan peer discovery.
- Genesis V3 parameters.

---

## Aturan utama

docufank V3 harus menjadi satu blockchain Layer 1 yang memiliki
native UTXO dan EVM dalam satu konsensus Proof of Work.

Maximum supply adalah 21.000.000 DOCU.

Founder mining cap adalah 7.000.000 DOCU.
Public mining cap adalah 14.000.000 DOCU.

Initial subsidy adalah 50 DOCU per blok.
Halving terjadi setiap 210.000 blok.

Miner yang menemukan blok menerima reward bloknya.
Reward miner lain tidak boleh dialihkan ke founder.

V2 tetap dipertahankan tanpa perubahan konsensus.

---

## 16. Parameter V3 yang telah disetujui

Status: APPROVED INITIAL PARAMETERS

| Parameter | Nilai |
|---|---|
| PoW hash algorithm | SHA-256d |
| Target block time | 600 seconds |
| EVM compatibility | Ethereum Cancun |
| Maximum block size | 4,194,304 bytes (4 MiB) |
| Initial block subsidy | 50 DOCU |
| Halving interval | 210,000 blocks |
| Maximum supply | 21,000,000 DOCU |
| Founder mining cap | 7,000,000 DOCU |
| Public mining cap | 14,000,000 DOCU |
| Genesis allocation | 0 DOCU |

### 16.1 Parameters awaiting approval

The following parameters are not finalized:

- Difficulty retarget interval.
- Difficulty adjustment formula and adjustment bounds.
- Timestamp validation window.
- EVM mainnet chain ID.
- EVM testnet chain ID.
- Native and EVM execution ordering.
- Coinbase subsidy and transaction fee encoding.

No implementation may silently assign permanent network identity
or consensus values for these unresolved parameters.
