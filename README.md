# Sirkula ERP

ERP self-hosted untuk satu PT distributor: pembelian, penjualan, stok dengan batch/kedaluwarsa/nomor seri, akuntansi, pajak, CRM, produksi, dan HR. Antarmukanya berbahasa Indonesia.

![Beranda](screenshots/beranda.png)

Semua layar di halaman ini diisi data contoh buatan (nama perusahaan dan orangnya fiktif).

## Cuplikan

| Pesanan penjualan | Saldo stok |
| --- | --- |
| ![Pesanan penjualan](screenshots/pesanan-penjualan.png) | ![Saldo stok](screenshots/saldo-stok.png) |

| Bagan akun | Neraca |
| --- | --- |
| ![Bagan akun](screenshots/bagan-akun.png) | ![Neraca](screenshots/neraca.png) |

| Pipeline CRM | Barang dan jasa |
| --- | --- |
| ![Pipeline CRM](screenshots/pipeline.png) | ![Barang dan jasa](screenshots/barang.png) |

## Isi

| Modul | Cakupan |
| --- | --- |
| Pembelian | Permintaan, RFQ, pesanan, penerimaan, tagihan, pembayaran, retur, persetujuan bertingkat |
| Penjualan | Penawaran, pesanan, surat jalan, faktur, pembayaran, retur, nota kredit, kasir (POS) |
| Persediaan | Batch, kedaluwarsa (FEFO), nomor seri, transfer, stok opname, picking, pengiriman |
| Keuangan | Jurnal, bagan akun, kas dan bank, aset tetap, anggaran, tutup periode, laporan |
| Pajak | PPN, pemotongan PPh, e-Faktur |
| Produksi | Daftar bahan, perintah kerja, kartu kerja, inspeksi mutu, subkontrak, MRP |
| CRM | Lead, pipeline, aktivitas, target dan komisi |
| HR | Karyawan, absensi, cuti, lembur, penggajian |

Selain itu ada peran dan hak akses per cabang, jejak audit, field tambahan per entitas (JSONB), impor data, cetak dokumen, dan cadangan terenkripsi.

## Teknologi

- **API:** Go, Gin, PostgreSQL 17, migrasi goose
- **Web:** Next.js 16, React 19, TypeScript
- Nilai uang dan jumlah disimpan sebagai desimal, bukan float

## Menjalankan dengan Docker

```bash
cp .env.example .env    # isi semua sandi dan kunci dengan nilai acak
docker compose up --build
```

Buka http://127.0.0.1:4500, lalu masuk dengan `SEED_ADMIN_EMAIL` dan `SEED_ADMIN_PASSWORD` dari `.env`. Compose menjalankan API dalam mode produksi, jadi rahasia yang lemah atau sandi admin di bawah 12 karakter ditolak.

## Menjalankan untuk pengembangan

Butuh Go 1.27 dan Node.js 22 ke atas. PostgreSQL tertanam dipakai, jadi Docker tidak wajib.

```bash
cp .env.example .env

cd api
go run ./cmd/db        # terminal 1: PostgreSQL
go run ./cmd/migrate   # sekali: skema dan akun admin
go run ./cmd/server    # terminal 2: API di port 4600

cd web
npm install
npm run dev            # terminal 3: web di port 4500
```

## Data contoh

Dengan API dan web menyala, dari folder `api`:

```bash
SEED_ADMIN_EMAIL=... SEED_ADMIN_PASSWORD=... SEED_DEMO_PASSWORD=... \
  go run ./cmd/seed-demo
```

`SEED_DEMO_PASSWORD` menjadi sandi akun contoh per peran (`owner@demo.sirkula.local`, `sales@demo.sirkula.local`, dan seterusnya). Jalankan hanya di database percobaan: transaksi yang sudah diposting tidak bisa dihapus.

## Tes

```bash
cd api && go vet ./... && go test ./...
cd web && npm run typecheck && npm test && npm run build
```

## Struktur

```
api/cmd/            server, worker, migrate, db, seed-demo, restore
api/internal/       satu paket per fungsi (sales, purchasing, inventory, ...)
api/db/migrations/  seluruh migrasi SQL
web/app/            rute Next.js
web/features/       layar per fungsi
web/components/     komponen bersama
```

## Status

Proyek ini masih dikembangkan dan belum dipakai di produksi.

- Parameter pajak dan ketenagakerjaan **belum diverifikasi** ahlinya. Cek terhadap peraturan yang berlaku sebelum dipakai.
- Sebagian layar (rekonsiliasi bank, batch pembayaran, penghapusan piutang, keluar karyawan) belum punya data contoh.
- Lisensi belum ditentukan.
