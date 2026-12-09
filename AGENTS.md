# AGENTS.md — KroomPrint (printer-wireless)

> Dibaca otomatis oleh Antigravity CLI (`agy`) atau AI assistant lain di awal setiap sesi.
> File ini adalah **titik masuk (entrypoint) utama** untuk memahami arsitektur, environment, dan aturan main project KroomPrint.

**Project:** KroomPrint · Wireless Printer Panel SaaS
**Stack Frontend:** React + Vite (Port `5174` dev)
**Stack Backend:** Go + SQLite + CUPS Print Spooler (Port `8088` dev)

---

## 1. Arsitektur Server & Host Environment

Project ini berjalan terpisah antara storage/development (Synology NAS) dan eksekusi hardware printing (CUPS host).

### NAS (Development & Storage)
- **Path:** Gunakan direktori checkout di lingkungan masing-masing; lokasi deployment disimpan di runbook privat.
- **Frontend Build:** `npm run build` -> menghasilkan direktori `dist/`
- **Backend Build:** `cd backend && go build -buildvcs=false -o kroomprint-backend .`

#### Host CUPS (Production Runner)
- **Akses host:** Rujuk inventaris privat untuk alamat host dan akun yang berwenang. Gunakan kunci SSH yang dikelola dan jangan simpan kredensial di Git.
- **Runner:** PM2 menjalankan binary backend dari mount NFS; nama proses dan lokasi binary dikelola di runbook privat.
- **Izin binary:** Pastikan akun layanan dapat mengeksekusi binary dari mount NFS.
- **Fungsi Utama:** Menerima file upload dari frontend, melakukan konversi/pemrosesan (Go backend), dan mendispatch print job ke daemon lokal CUPS via native IPP & fallback `lp`.
- **SQLite produksi:** Simpan basis data pada disk lokal host CUPS, bukan mount NAS, untuk menghindari lock contention. Pertahankan pengaturan WAL dan busy timeout.
- **Auth:** RBAC multi-role aktif (admin/user/guest). Publik penuh: `GET /api/health` & `POST /api/auth/login`. Guest read-only via `optAuth` (baca printers/jobs/history/settings, SSE, diagnostics). Mutasi cetak wajib staff (`admin`/`user`): `POST /api/jobs`, cancel/pause/resume/retry/release, test-print, `PUT /api/settings`. Admin eksklusif: kelola printer/users/discovery, reset data, test-cups, clear history, `/uploads`. Token HMAC-SHA256 12-jam. Akun awal disiapkan melalui prosedur privat dengan kredensial unik; jangan dokumentasikan nilai kredensial atau gunakan ulang sandi.

### Lingkungan Browser E2E / UI Automation
- Jalankan browser E2E di lingkungan pengujian yang disetujui. Ambil konfigurasi akses dari runbook privat.
- Gunakan lingkungan tersebut untuk Playwright dan pengujian UI; simpan konfigurasi khusus host di luar repositori publik.
- **DILARANG KERAS** menjalankan browser/playwright di NAS (berat; cache sudah di-uninstall).

---

## 2. Aturan Operasional Kritis (Guardrails)

### CUPS & Hardware Printing (Epson L3210)
1. **Konflik Kernel `usblp`:** Daemon CUPS (via `libusb`) akan gagal berkomunikasi dengan printer fisik Epson L3210 jika modul kernel `usblp` sedang di-load oleh sistem.
   - **Solusi:** Modul `usblp` **wajib** di-blacklist secara permanen di `amba` (`/etc/modprobe.d/blacklist-usblp.conf`).
2. **Monochrome Print Flag:** Untuk printer Epson ESC/P-R (seperti L3210), mencetak dokumen monochrome **harus** menggunakan opsi `-o Ink=MONO` pada perintah `lp`.
   - Menggunakan `-o print-color-mode=monochrome` atau `ColorModel=Gray` akan menghasilkan halaman kosong karena format raster tidak dapat didekode oleh filter epson.
3. **Pencegahan Stuck Queue (Pre-flight):** Jika ada print job berupa raw text (misal hasil echo ke `lp`) yang tersangkut di queue, CUPS akan mem-block *semua* job PDF selanjutnya yang valid.
   - **Solusi Kode:** Backend Go **selalu** menjalankan `cancel -a <printer>`, `cupsenable <printer>`, dan `cupsaccept <printer>` tepat sebelum mendispatch job baru ke local `lp`.
4. **Penanganan False Failure CUPS (`stopped: job-completed-with-errors`):** Filter driver Epson mengeluarkan sinyal notice stderr non-fatal saat mentransfer byte terakhir ke USB. Status `stopped` dengan reason `job-completed-with-errors` dihitung sebagai **`completed`** oleh backend, bukan failed. Ini mencegah UI memunculkan status gagal palsu dan mencegah user melakukan *Retry* yang memicu *double print*.
5. **Fit to Page, Orientation & Custom Scaling:** Feed fisik hardware printer desktop (Epson L3210) selalu memasukkan kertas pada sisi pendek (portrait). Normalisasi PDF di backend (`formatPDFForPrint`) merotasi kanvas 270° saat mode Landscape dipilih, menerapkan persentase skala (`scalePercent`, misal 50%) atau mode fit/shrink/actual, dan memformat PDF ke ukuran feed fisik target (`sheetW` x `sheetH`) via Ghostscript `pdfwrite` tanpa merusak kualitas vektor. Dokumen dikirim ke CUPS dengan `opts.Orientation = "portrait"` dan `opts.Scaling = "Actual size"` sehingga CUPS tidak lagi memotong dokumen landscape atau menolak skala kustom user.
6. **Fit to Page, Orientation & Custom Scaling:** Feed fisik hardware printer desktop (Epson L3210) selalu memasukkan kertas pada sisi pendek (portrait). Normalisasi PDF di backend (`formatPDFForPrint`) merotasi kanvas 270° saat mode Landscape dipilih, menerapkan persentase skala (`scalePercent`, misal 50%) atau mode fit/shrink/actual, dan memformat PDF ke ukuran feed fisik target (`sheetW` x `sheetH`) via Ghostscript `pdfwrite` tanpa merusak kualitas vektor. Dokumen dikirim ke CUPS dengan `opts.Orientation = "portrait"` dan `opts.Scaling = "Actual size"` sehingga CUPS tidak lagi memotong dokumen landscape atau menolak skala kustom user.

### Frontend UI, Auth & History Isolation
1. **Unauthenticated Default (Guest Mode):** Aplikasi tidak lagi memblokir akses pengguna awal dengan login wall layar penuh. Pengunjung tanpa token langsung memuat App Shell dalam role `guest` dan dapat memantau status Dashboard, Daftar Printer, Antrian (Queue), Riwayat, dan Print Studio secara read-only.
2. **Action Interception (Login Modal):** Ketika pengguna `guest` melakukan aksi protektif (drag/drop dokumen ke area Print Studio, klik tombol browse, scan kamera, atau klik Sign in), sistem menampilkan `LoginModal` (Bugster Glassmorphism style) tanpa reload halaman. Setelah sign in berhasil, pengguna dapat langsung melanjutkan proses cetak.
3. **Isolasi Riwayat Cetak (Per-User History):**
   - Riwayat cetak (`GET /api/history`) terisolasi per akun user (`WHERE user = ?`).
   - Akun non-admin (Standard User) hanya dapat melihat riwayat dokumen miliknya sendiri.
   - Akun Admin secara default melihat riwayat pribadinya (`My Prints`), serta disediakan switcher khusus `All Users (Audit)` untuk memantau log audit lengkap seluruh organisasi.
   - Pengunjung `guest` mendapatkan tampilan hero card edukatif untuk login dan tidak dapat mengakses data riwayat pengguna lain.
4. **Konfigurasi Halaman Settings (7 Fitur Utama & Adaptasi Role):**
   - **Diagnostics**: Terbuka untuk semua role (`GET /api/diagnostics/network` via `optAuth`). Mengukur real-time latency socket CUPS, Gateway, Spool Storage, dan seluruh printer terdaftar.
   - **CUPS Server & Remote Connectivity**: Admin dapat mengedit URL CUPS dan melakukan live TCP ping test (`POST /api/settings/test-cups`). Standard User & Guest melihat status live "Connected".
   - **Account & Workspace**: Menampilkan identitas user (`IconCrown` untuk Admin, `IconUser` untuk Standard User, `IconEye` untuk Guest). Modal *Change Password* (`POST /api/auth/change-password`) aktif untuk user terotentikasi. *Danger Zone* (Reset All Data) dikunci eksklusif untuk Admin.
   - **Compact Queue View**: Toggle `settings.compactQueue` mengubah tampilan antrian di `QueuePage` menjadi format tabel berdensitas tinggi dengan switcher instan di header.
   - **Dark Mode (Glassmorphism Dark)**: Sinkronisasi real-time via CSS variables di `index.css` (`html.dark`) dan `settings.darkMode`.
   - **Job Notifications**: Terintegrasi dengan Web Notification API native browser (`Notification.requestPermission()`) dan in-app toasts.
   - **Auto-Refresh**: Mengontrol cadence polling background secara dinamis.
5. **Zero-Emoji Compliance:** DILARANG KERAS menggunakan karakter emoji Unicode (`❌`, `👑`, `👤`, `👁️`, `🔒`, `⚠️`, `✓`, `✕`, `🗑️`, dll.) di seluruh komponen UI.
6. **Mandatory Native SVG Icons:** Semua icon dan visual badge wajib menggunakan komponen SVG stroke native yang selaras dengan Bugster Design System (diekspor dari `src/components/ui/icons.jsx`).
7. **User Avatars & Logos:** Avatar pengguna menggunakan kontainer rounded square geometris (`rounded-[11px] border-2 border-dark-black-900`) dengan icon SVG role (`IconCrown` untuk Admin, `IconUser` untuk Standard User, `IconEye` untuk Guest).

### PM2 & Eksekusi Node/Go
- Log backend Go dikelola oleh PM2 pada host CUPS.
- Saat me-rebuild backend Go, selalu pastikan menggunakan flag `-buildvcs=false` jika dijalankan dalam folder yang sedang dimount dari jaringan (NAS) untuk menghindari error VCS status.
- **Locale Wajib di PM2 (LANG):** Proses spawn PM2 **tanpa LANG** membuat filter chain CUPS menghasilkan `Sent 0 bytes` secara SILENT sementara CUPS melaporkan job sukses (~50% gagal "acak").
  - **Solusi:** `ecosystem.config.cjs` memuat `LANG/LANGUAGE/LC_ALL` + belt-and-suspenders inject env di `dispatchPrintJob`. **Dilarang hapus** saat cleanup env.
- **PDF Vector Normalization:** `ensurePrintablePDF` memperbaiki metadata rusak (float `/Rotate`, crop box non-standar) via Ghostscript pdfwrite **tanpa mengubah geometri halaman** — TIDAK ada `-paper A4` dan TIDAK ada `-expand`, supaya ukuran kertas yang dipilih user benar-benar dihormati. Penskalaan ke kertas dilakukan CUPS via `print-scaling`.
- **Status Job = IPP Authoritative:** Status sukses/gagal dibaca via `GetJobStateIPP` (discovery/jobstate.go).
- **RBAC:** Role enum `admin|user|guest`; matriks izin lengkap ada di `docs/PRINTING_PIPELINE.md` dan kode `Handler()`. Guest read-only; user boleh cetak; admin penuh + manajemen users.

> 📚 **Dokumentasi mendalam pipeline cetak, kronologi debugging 5-lapis, dan troubleshooting:** [`docs/PRINTING_PIPELINE.md`](docs/PRINTING_PIPELINE.md)

---

## 3. Workflow & Debugging SSH

- Akses host CUPS sesuai prosedur di runbook privat; jangan masukkan alamat internal, nama akun, kunci, atau kata sandi ke dokumentasi publik.
- **Perintah diagnostik di host CUPS:**
  - `lpstat -p` (Status printer)
  - `lpstat -o` (Status antrian / jobs)
  - `lpstat -W completed` (Riwayat jobs selesai — **ingat: mencampur aborted, bukan bukti sukses**)
   - Periksa log CUPS dengan akun yang berwenang; gunakan perintah diagnostik dari runbook privat tanpa menyisipkan kredensial.
  - **Metrik penentu keberhasilan fisik:** `grep "Sent [0-9]+ bytes"` untuk job terkait — `Sent 0 bytes` = gagal senyap meski CUPS bilang completed.
  - Status job authoritative: fungsi `GetJobStateIPP` (discovery/jobstate.go) — lihat `docs/PRINTING_PIPELINE.md` §2 Lapis 3.

---

## 4. Alur Integrasi (E2E)
- **Frontend** mengirim request ke Backend (`/api/jobs`).
- **Backend (Go)** menyimpan status job di SQLite, mendownload/memvalidasi file.
- **Backend (Go)** menjalankan perintah `lp` secara lokal pada host CUPS.
- **CUPS** memproses file melalui filter chain dan mengirim via USB ke printer fisik.
- **Backend** memantau status CUPS dan mem-broadcast update via Server-Sent Events (SSE) ke frontend secara real-time.
