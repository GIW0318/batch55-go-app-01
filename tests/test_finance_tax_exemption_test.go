package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-finance-03"
)

func mustTax(t *testing.T) *impl.FinanceTaxExemption {
	t.Helper()
	f, err := impl.NewTaxExemption(map[string]int64{"saas": 1000, "hardware": 600, "support": 800})
	if err != nil {
		t.Fatalf("NewTaxExemption returned error: %v", err)
	}
	return f
}

func mustCertificate(t *testing.T, f *impl.FinanceTaxExemption, customerID, certificateID string, categories []string, region string, validFrom, validTo int64) impl.TaxCertificate {
	t.Helper()
	cert, err := f.RegisterCertificate(customerID, certificateID, categories, region, validFrom, validTo)
	if err != nil {
		t.Fatalf("RegisterCertificate(%q) returned error: %v", certificateID, err)
	}
	return cert
}

func mustInvoice(t *testing.T, f *impl.FinanceTaxExemption, invoiceID, customerID, shipTo string) impl.Invoice {
	t.Helper()
	invoice, err := f.OpenInvoice(invoiceID, customerID, shipTo)
	if err != nil {
		t.Fatalf("OpenInvoice(%q) returned error: %v", invoiceID, err)
	}
	return invoice
}

func mustLine(t *testing.T, f *impl.FinanceTaxExemption, invoiceID, lineID, category string, amountCents int64) impl.InvoiceLine {
	t.Helper()
	line, err := f.AddLine(invoiceID, lineID, category, amountCents)
	if err != nil {
		t.Fatalf("AddLine(%q) returned error: %v", lineID, err)
	}
	return line
}

func TestOpenInvoiceRejectsDuplicateID(t *testing.T) {
	f := mustTax(t)
	mustInvoice(t, f, "inv-1", "c1", "CA")
	if _, err := f.OpenInvoice("inv-1", "c1", "CA"); !errors.Is(err, impl.ErrInvoiceExists) {
		t.Fatalf("duplicate OpenInvoice error = %v, want %v", err, impl.ErrInvoiceExists)
	}
}

func TestAddLineRejectsUnknownCategory(t *testing.T) {
	f := mustTax(t)
	mustInvoice(t, f, "inv-1", "c1", "CA")
	if _, err := f.AddLine("inv-1", "l1", "food", 10000); !errors.Is(err, impl.ErrUnknownTaxCategory) {
		t.Fatalf("unknown category error = %v, want %v", err, impl.ErrUnknownTaxCategory)
	}
}

func TestDetermineWithValidCertificateIsExempt(t *testing.T) {
	f := mustTax(t)
	cert := mustCertificate(t, f, "c1", "cert-1", []string{"saas"}, "CA", 0, 1000)
	verified, err := f.VerifyCertificate(cert.CertificateID, 100)
	if err != nil {
		t.Fatalf("VerifyCertificate returned error: %v", err)
	}
	if verified.State != impl.CertificateValid {
		t.Fatalf("certificate state = %q, want %q", verified.State, impl.CertificateValid)
	}
	mustInvoice(t, f, "inv-1", "c1", "CA")
	line := mustLine(t, f, "inv-1", "l1", "saas", 10000)
	if line.State != impl.LinePendingDetermination {
		t.Fatalf("line state after add = %q, want %q", line.State, impl.LinePendingDetermination)
	}
	det, err := f.DetermineLine("inv-1", "l1", 150)
	if err != nil {
		t.Fatalf("DetermineLine returned error: %v", err)
	}
	if !det.Exempt || det.PendingCertificate {
		t.Fatalf("determination exempt/pending = %v/%v, want true/false", det.Exempt, det.PendingCertificate)
	}
	if det.TaxCents != 0 {
		t.Fatalf("exempt tax = %d, want 0", det.TaxCents)
	}
	if det.CertificateID != "cert-1" || det.CertificateVersion != 1 {
		t.Fatalf("determination certificate = %q v%d, want cert-1 v1", det.CertificateID, det.CertificateVersion)
	}
	if det.ShipTo != "CA" || det.Category != "saas" || det.LineVersion != 1 || det.DeterminedAt != 150 {
		t.Fatalf("determination basis = %+v, want CA/saas/v1/150", det)
	}
	total, err := f.InvoiceTaxTotal("inv-1")
	if err != nil {
		t.Fatalf("InvoiceTaxTotal returned error: %v", err)
	}
	if total != 0 {
		t.Fatalf("invoice total = %d, want 0", total)
	}
}

func TestDetermineWithoutCertificateUsesStandardRate(t *testing.T) {
	f := mustTax(t)
	mustInvoice(t, f, "inv-1", "c1", "CA")
	mustLine(t, f, "inv-1", "l1", "saas", 10000)
	det, err := f.DetermineLine("inv-1", "l1", 150)
	if err != nil {
		t.Fatalf("DetermineLine returned error: %v", err)
	}
	if det.Exempt || det.PendingCertificate {
		t.Fatalf("determination exempt/pending = %v/%v, want false/false", det.Exempt, det.PendingCertificate)
	}
	if det.TaxRateBps != 1000 || det.TaxCents != 1000 {
		t.Fatalf("tax rate/tax = %d/%d, want 1000/1000", det.TaxRateBps, det.TaxCents)
	}
	total, err := f.InvoiceTaxTotal("inv-1")
	if err != nil {
		t.Fatalf("InvoiceTaxTotal returned error: %v", err)
	}
	if total != 1000 {
		t.Fatalf("invoice total = %d, want 1000", total)
	}
}

func TestExpiredCertificateMarksLinePending(t *testing.T) {
	f := mustTax(t)
	cert := mustCertificate(t, f, "c1", "cert-1", []string{"saas"}, "CA", 0, 100)
	if _, err := f.VerifyCertificate(cert.CertificateID, 50); err != nil {
		t.Fatalf("VerifyCertificate returned error: %v", err)
	}
	mustInvoice(t, f, "inv-1", "c1", "CA")
	mustLine(t, f, "inv-1", "l1", "saas", 10000)
	det, err := f.DetermineLine("inv-1", "l1", 200)
	if err != nil {
		t.Fatalf("DetermineLine returned error: %v", err)
	}
	if det.Exempt {
		t.Fatalf("expired certificate produced exempt line")
	}
	if !det.PendingCertificate {
		t.Fatalf("pending certificate = false, want true")
	}
	if det.TaxCents != 1000 {
		t.Fatalf("provisional tax = %d, want 1000", det.TaxCents)
	}
	total, err := f.InvoiceTaxTotal("inv-1")
	if err != nil {
		t.Fatalf("InvoiceTaxTotal returned error: %v", err)
	}
	if total != 1000 {
		t.Fatalf("invoice total = %d, want provisional 1000", total)
	}
}

func TestRecalculateAfterRemediationOnlyPendingLine(t *testing.T) {
	f := mustTax(t)
	expired := mustCertificate(t, f, "c1", "cert-expired", []string{"saas"}, "CA", 0, 100)
	if _, err := f.VerifyCertificate(expired.CertificateID, 50); err != nil {
		t.Fatalf("VerifyCertificate returned error: %v", err)
	}
	mustInvoice(t, f, "inv-1", "c1", "CA")
	mustLine(t, f, "inv-1", "l-hardware", "hardware", 5000)
	mustLine(t, f, "inv-1", "l-saas", "saas", 10000)
	if _, err := f.DetermineLine("inv-1", "l-hardware", 150); err != nil {
		t.Fatalf("DetermineLine hardware returned error: %v", err)
	}
	if _, err := f.DetermineLine("inv-1", "l-saas", 200); err != nil {
		t.Fatalf("DetermineLine saas returned error: %v", err)
	}
	fresh := mustCertificate(t, f, "c1", "cert-fresh", []string{"saas"}, "CA", 0, 1000)
	if _, err := f.VerifyCertificate(fresh.CertificateID, 300); err != nil {
		t.Fatalf("VerifyCertificate fresh returned error: %v", err)
	}
	remediation, err := f.SubmitRemediation("inv-1", "l-saas", fresh.CertificateID, 300)
	if err != nil {
		t.Fatalf("SubmitRemediation returned error: %v", err)
	}
	if remediation.State != impl.RemediationSubmitted {
		t.Fatalf("remediation state = %q, want %q", remediation.State, impl.RemediationSubmitted)
	}
	if _, err := f.VerifyRemediation(remediation.CaseID, 300); err != nil {
		t.Fatalf("VerifyRemediation returned error: %v", err)
	}
	det, err := f.RecalculateLine(remediation.CaseID, 300)
	if err != nil {
		t.Fatalf("RecalculateLine returned error: %v", err)
	}
	if !det.Exempt || det.TaxCents != 0 || det.CertificateID != "cert-fresh" {
		t.Fatalf("recalculated determination = %+v, want exempt cert-fresh", det)
	}
	if det.LineVersion != 2 {
		t.Fatalf("recalculated line version = %d, want 2", det.LineVersion)
	}
	hardware, err := f.LineBasis("inv-1", "l-hardware")
	if err != nil {
		t.Fatalf("LineBasis hardware returned error: %v", err)
	}
	if hardware.TaxCents != 300 || hardware.LineVersion != 1 || hardware.Exempt {
		t.Fatalf("hardware basis = %+v, want unchanged 300 at version 1", hardware)
	}
	total, err := f.InvoiceTaxTotal("inv-1")
	if err != nil {
		t.Fatalf("InvoiceTaxTotal returned error: %v", err)
	}
	if total != 300 {
		t.Fatalf("invoice total = %d, want 300", total)
	}
}

func TestRecalculateRejectedBeforeVerification(t *testing.T) {
	f := mustTax(t)
	expired := mustCertificate(t, f, "c1", "cert-expired", []string{"saas"}, "CA", 0, 100)
	if _, err := f.VerifyCertificate(expired.CertificateID, 50); err != nil {
		t.Fatalf("VerifyCertificate returned error: %v", err)
	}
	mustInvoice(t, f, "inv-1", "c1", "CA")
	mustLine(t, f, "inv-1", "l1", "saas", 10000)
	if _, err := f.DetermineLine("inv-1", "l1", 200); err != nil {
		t.Fatalf("DetermineLine returned error: %v", err)
	}
	fresh := mustCertificate(t, f, "c1", "cert-fresh", []string{"saas"}, "CA", 0, 1000)
	remediation, err := f.SubmitRemediation("inv-1", "l1", fresh.CertificateID, 200)
	if err != nil {
		t.Fatalf("SubmitRemediation returned error: %v", err)
	}
	if _, err := f.RecalculateLine(remediation.CaseID, 200); !errors.Is(err, impl.ErrCaseNotVerified) {
		t.Fatalf("recalculate before verify error = %v, want %v", err, impl.ErrCaseNotVerified)
	}
}

func TestRecalculateRejectedForSentInvoice(t *testing.T) {
	f := mustTax(t)
	expired := mustCertificate(t, f, "c1", "cert-expired", []string{"saas"}, "CA", 0, 100)
	if _, err := f.VerifyCertificate(expired.CertificateID, 50); err != nil {
		t.Fatalf("VerifyCertificate returned error: %v", err)
	}
	mustInvoice(t, f, "inv-1", "c1", "CA")
	mustLine(t, f, "inv-1", "l1", "saas", 10000)
	if _, err := f.DetermineLine("inv-1", "l1", 200); err != nil {
		t.Fatalf("DetermineLine returned error: %v", err)
	}
	fresh := mustCertificate(t, f, "c1", "cert-fresh", []string{"saas"}, "CA", 0, 1000)
	if _, err := f.VerifyCertificate(fresh.CertificateID, 300); err != nil {
		t.Fatalf("VerifyCertificate fresh returned error: %v", err)
	}
	remediation, err := f.SubmitRemediation("inv-1", "l1", fresh.CertificateID, 300)
	if err != nil {
		t.Fatalf("SubmitRemediation returned error: %v", err)
	}
	if _, err := f.VerifyRemediation(remediation.CaseID, 300); err != nil {
		t.Fatalf("VerifyRemediation returned error: %v", err)
	}
	sent, err := f.SendInvoice("inv-1", 400)
	if err != nil {
		t.Fatalf("SendInvoice returned error: %v", err)
	}
	if !sent.Sent || sent.SentAt != 400 {
		t.Fatalf("sent invoice = %+v, want sent at 400", sent)
	}
	if _, err := f.RecalculateLine(remediation.CaseID, 400); !errors.Is(err, impl.ErrInvoiceSent) {
		t.Fatalf("recalculate sent invoice error = %v, want %v", err, impl.ErrInvoiceSent)
	}
	basis, err := f.LineBasis("inv-1", "l1")
	if err != nil {
		t.Fatalf("LineBasis returned error: %v", err)
	}
	if !basis.PendingCertificate || basis.TaxCents != 1000 {
		t.Fatalf("basis after rejected recalc = %+v, want pending 1000", basis)
	}
}

func TestVerifyRemediationRejectsExpiredCertificate(t *testing.T) {
	f := mustTax(t)
	cert := mustCertificate(t, f, "c1", "cert-1", []string{"saas"}, "CA", 0, 100)
	if _, err := f.VerifyCertificate(cert.CertificateID, 50); err != nil {
		t.Fatalf("VerifyCertificate returned error: %v", err)
	}
	mustInvoice(t, f, "inv-1", "c1", "CA")
	mustLine(t, f, "inv-1", "l1", "saas", 10000)
	if _, err := f.DetermineLine("inv-1", "l1", 200); err != nil {
		t.Fatalf("DetermineLine returned error: %v", err)
	}
	remediation, err := f.SubmitRemediation("inv-1", "l1", cert.CertificateID, 200)
	if err != nil {
		t.Fatalf("SubmitRemediation returned error: %v", err)
	}
	rejected, err := f.VerifyRemediation(remediation.CaseID, 200)
	if !errors.Is(err, impl.ErrRemediationRejected) {
		t.Fatalf("VerifyRemediation error = %v, want %v", err, impl.ErrRemediationRejected)
	}
	if rejected.State != impl.RemediationRejected {
		t.Fatalf("case state = %q, want %q", rejected.State, impl.RemediationRejected)
	}
	basis, err := f.LineBasis("inv-1", "l1")
	if err != nil {
		t.Fatalf("LineBasis returned error: %v", err)
	}
	if !basis.PendingCertificate {
		t.Fatalf("line left pending certificate state after rejection")
	}
}

func TestMarkPendingCertificateRecordsProvisionalTax(t *testing.T) {
	f := mustTax(t)
	mustInvoice(t, f, "inv-1", "c1", "CA")
	mustLine(t, f, "inv-1", "l1", "saas", 10000)
	line, err := f.MarkPendingCertificate("inv-1", "l1", "missing-certificate", 100)
	if err != nil {
		t.Fatalf("MarkPendingCertificate returned error: %v", err)
	}
	if line.State != impl.LinePendingCertificate {
		t.Fatalf("line state = %q, want %q", line.State, impl.LinePendingCertificate)
	}
	basis, err := f.LineBasis("inv-1", "l1")
	if err != nil {
		t.Fatalf("LineBasis returned error: %v", err)
	}
	if !basis.PendingCertificate || basis.TaxCents != 1000 || basis.Reason != "missing-certificate" {
		t.Fatalf("pending basis = %+v, want pending provisional 1000 with reason", basis)
	}
	total, err := f.InvoiceTaxTotal("inv-1")
	if err != nil {
		t.Fatalf("InvoiceTaxTotal returned error: %v", err)
	}
	if total != 1000 {
		t.Fatalf("invoice total = %d, want 1000", total)
	}
}

func TestDetermineLineOnlyOnce(t *testing.T) {
	f := mustTax(t)
	mustInvoice(t, f, "inv-1", "c1", "CA")
	mustLine(t, f, "inv-1", "l1", "saas", 10000)
	if _, err := f.DetermineLine("inv-1", "l1", 100); err != nil {
		t.Fatalf("first DetermineLine returned error: %v", err)
	}
	if _, err := f.DetermineLine("inv-1", "l1", 110); !errors.Is(err, impl.ErrLineAlreadyDetermined) {
		t.Fatalf("second DetermineLine error = %v, want %v", err, impl.ErrLineAlreadyDetermined)
	}
}

func TestDeterminationSnapshotUnaffectedByLaterCertificateState(t *testing.T) {
	f := mustTax(t)
	cert := mustCertificate(t, f, "c1", "cert-1", []string{"saas"}, "CA", 0, 1000)
	if _, err := f.VerifyCertificate(cert.CertificateID, 100); err != nil {
		t.Fatalf("VerifyCertificate returned error: %v", err)
	}
	mustInvoice(t, f, "inv-1", "c1", "CA")
	mustLine(t, f, "inv-1", "l1", "saas", 10000)
	if _, err := f.DetermineLine("inv-1", "l1", 150); err != nil {
		t.Fatalf("DetermineLine returned error: %v", err)
	}
	if err := f.RevokeCertificate(cert.CertificateID, 200); err != nil {
		t.Fatalf("RevokeCertificate returned error: %v", err)
	}
	basis, err := f.LineBasis("inv-1", "l1")
	if err != nil {
		t.Fatalf("LineBasis returned error: %v", err)
	}
	if !basis.Exempt || basis.CertificateID != "cert-1" || basis.CertificateVersion != 1 {
		t.Fatalf("basis = %+v, want frozen exempt cert-1 v1", basis)
	}
	total, err := f.InvoiceTaxTotal("inv-1")
	if err != nil {
		t.Fatalf("InvoiceTaxTotal returned error: %v", err)
	}
	if total != 0 {
		t.Fatalf("invoice total = %d, want 0", total)
	}
}

func TestSendInvoiceLocksLines(t *testing.T) {
	f := mustTax(t)
	mustInvoice(t, f, "inv-1", "c1", "CA")
	mustLine(t, f, "inv-1", "l1", "saas", 10000)
	if _, err := f.SendInvoice("inv-1", 100); err != nil {
		t.Fatalf("SendInvoice returned error: %v", err)
	}
	if _, err := f.AddLine("inv-1", "l2", "saas", 1000); !errors.Is(err, impl.ErrInvoiceSent) {
		t.Fatalf("AddLine after send error = %v, want %v", err, impl.ErrInvoiceSent)
	}
	if _, err := f.DetermineLine("inv-1", "l1", 110); !errors.Is(err, impl.ErrInvoiceSent) {
		t.Fatalf("DetermineLine after send error = %v, want %v", err, impl.ErrInvoiceSent)
	}
	if _, err := f.MarkPendingCertificate("inv-1", "l1", "late", 110); !errors.Is(err, impl.ErrInvoiceSent) {
		t.Fatalf("MarkPendingCertificate after send error = %v, want %v", err, impl.ErrInvoiceSent)
	}
}

func TestInvoiceTaxTotalConservation(t *testing.T) {
	f := mustTax(t)
	cert := mustCertificate(t, f, "c1", "cert-1", []string{"saas"}, "CA", 0, 1000)
	if _, err := f.VerifyCertificate(cert.CertificateID, 100); err != nil {
		t.Fatalf("VerifyCertificate returned error: %v", err)
	}
	mustInvoice(t, f, "inv-1", "c1", "CA")
	mustLine(t, f, "inv-1", "l-saas-exempt", "saas", 10000)
	mustLine(t, f, "inv-1", "l-hardware", "hardware", 5000)
	mustLine(t, f, "inv-1", "l-support", "support", 2000)
	if _, err := f.DetermineLine("inv-1", "l-saas-exempt", 150); err != nil {
		t.Fatalf("DetermineLine exempt returned error: %v", err)
	}
	if _, err := f.DetermineLine("inv-1", "l-hardware", 150); err != nil {
		t.Fatalf("DetermineLine hardware returned error: %v", err)
	}
	if _, err := f.DetermineLine("inv-1", "l-support", 150); err != nil {
		t.Fatalf("DetermineLine support returned error: %v", err)
	}
	total, err := f.InvoiceTaxTotal("inv-1")
	if err != nil {
		t.Fatalf("InvoiceTaxTotal returned error: %v", err)
	}
	if total != 460 {
		t.Fatalf("invoice total = %d, want 460", total)
	}
	for _, lineID := range []string{"l-saas-exempt", "l-hardware", "l-support"} {
		basis, err := f.LineBasis("inv-1", lineID)
		if err != nil {
			t.Fatalf("LineBasis(%q) returned error: %v", lineID, err)
		}
		if basis.TaxCents < 0 {
			t.Fatalf("line %q tax = %d, want non-negative", lineID, basis.TaxCents)
		}
	}
}

func TestExportByCategoryReturnsCurrentBasis(t *testing.T) {
	f := mustTax(t)
	cert := mustCertificate(t, f, "c1", "cert-1", []string{"saas"}, "CA", 0, 1000)
	if _, err := f.VerifyCertificate(cert.CertificateID, 100); err != nil {
		t.Fatalf("VerifyCertificate returned error: %v", err)
	}
	mustInvoice(t, f, "inv-1", "c1", "CA")
	mustInvoice(t, f, "inv-2", "c2", "CA")
	mustLine(t, f, "inv-1", "l1", "saas", 10000)
	mustLine(t, f, "inv-1", "l2", "hardware", 5000)
	mustLine(t, f, "inv-2", "l1", "saas", 3000)
	for _, target := range [][2]string{{"inv-1", "l1"}, {"inv-1", "l2"}, {"inv-2", "l1"}} {
		if _, err := f.DetermineLine(target[0], target[1], 150); err != nil {
			t.Fatalf("DetermineLine(%v) returned error: %v", target, err)
		}
	}
	rows, err := f.ExportByCategory("saas")
	if err != nil {
		t.Fatalf("ExportByCategory returned error: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("exported rows = %d, want 2", len(rows))
	}
	if rows[0].InvoiceID != "inv-1" || rows[1].InvoiceID != "inv-2" {
		t.Fatalf("export order = %q,%q, want inv-1,inv-2", rows[0].InvoiceID, rows[1].InvoiceID)
	}
	for _, row := range rows {
		if row.Category != "saas" {
			t.Fatalf("exported category = %q, want saas", row.Category)
		}
	}
}
