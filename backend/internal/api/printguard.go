package api

import (
	"fmt"
	"os/exec"
	"strings"

	"kroomprint/backend/internal/discovery"
	"kroomprint/backend/internal/store"
)

// ensureAbortOnError sets the CUPS queue's printer-error-policy to abort-job.
//
// The CUPS default (stop-printer) requeues the current job when the backend
// loses the printer, e.g. the operator powers the printer off while it waits
// for paper. When the printer comes back (udev hotplug or our own cupsenable
// pre-flight) CUPS resends the WHOLE job, so pages that already came out are
// printed a second time. abort-job ends the job instead; the operator then
// reprints only the missing pages. Applied once per queue per process.
func (s *Server) ensureAbortOnError(printerName string) {
	if printerName == "" {
		return
	}
	if _, done := s.errorPolicySet.Load(printerName); done {
		return
	}
	cmd := fmt.Sprintf("lpadmin -p %s -o printer-error-policy=abort-job", shellQuote(printerName))
	var out string
	var err error
	if discovery.IsSSHURL(s.cfg.CUPSURL) {
		userHost := s.cfg.CUPSSSH
		if userHost == "" {
			userHost = discovery.NormalizeSSHHost(s.cfg.CUPSURL)
		}
		out, err = discovery.SSHRunSimple(userHost, cmd+" 2>&1")
	} else {
		var b []byte
		b, err = exec.Command("lpadmin", "-p", printerName, "-o", "printer-error-policy=abort-job").CombinedOutput()
		out = string(b)
	}
	if err != nil {
		if s.log != nil {
			s.log.Printf("set error-policy abort-job on %s failed (%v): %s — run manually: sudo %s", printerName, err, strings.TrimSpace(out), cmd)
		}
		return
	}
	s.errorPolicySet.Store(printerName, true)
	if s.log != nil {
		s.log.Printf("printer %s: error-policy=abort-job (no full reprint after power cycle)", printerName)
	}
}

// printingAlert returns an operator message when the printer is blocked
// mid-job (paper out, jam, cover open). "" when nothing is wrong.
func printingAlert(reasons []string) string {
	switch {
	case hasAlert(reasons, "media-empty", "media-needed"):
		return "Kertas habis. Isi kertas, lalu tekan tombol kertas di printer untuk melanjutkan. Jangan matikan printer."
	case hasAlert(reasons, "media-jam"):
		return "Kertas macet. Tarik kertas yang macet, lalu tekan tombol kertas di printer. Jangan matikan printer."
	case hasAlert(reasons, "door-open", "cover-open"):
		return "Tutup printer terbuka. Tutup kembali untuk melanjutkan."
	}
	return ""
}

// syncPrintingAlert stores the printer's live blocking alert on a printing
// job so the queue shows why it is not moving, and clears it once resolved.
// Returns true while the printer is blocked.
func (s *Server) syncPrintingAlert(j *store.Job, p store.Printer) bool {
	msg := printingAlert(s.printerAlerts(p))
	if msg != j.Error {
		j.Error = msg
		_ = s.store.UpdateJob(*j)
		if s.hub != nil {
			s.hub.Broadcast("job_updated", *j)
		}
	}
	return msg != ""
}

// abortedJobMessage explains a job CUPS ended mid-print. With abort-job this
// is typically the printer being switched off or unplugged during the job.
func abortedJobMessage(reasons string) string {
	msg := "Cetak terhenti (printer dimatikan atau kabel terlepas). Job tidak diulang otomatis supaya halaman yang sudah keluar tidak tercetak dua kali. Cetak ulang hanya halaman yang belum keluar lewat Page Range."
	if reasons != "" {
		msg += " [" + reasons + "]"
	}
	return msg
}
