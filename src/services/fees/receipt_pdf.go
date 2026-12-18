package fees

import (
	"fmt"
	"strings"

	"vidhya-service/src/platform/pdf"
)

// Money formats an amount the Indian way: 1234567.5 -> "12,34,567.50".
func Money(v float64) string {
	p := paise(v)
	neg := p < 0
	if neg {
		p = -p
	}
	r := fmt.Sprintf("%d", p/100)
	if len(r) > 3 {
		head, tail := r[:len(r)-3], r[len(r)-3:]
		var groups []string
		for len(head) > 2 {
			groups = append([]string{head[len(head)-2:]}, groups...)
			head = head[:len(head)-2]
		}
		if head != "" {
			groups = append([]string{head}, groups...)
		}
		r = strings.Join(groups, ",") + "," + tail
	}
	if neg {
		r = "-" + r
	}
	return fmt.Sprintf("%s.%02d", r, p%100)
}

// ReceiptPDF renders a receipt as a one-page A4 PDF.
func ReceiptPDF(rc *Receipt) []byte {
	d := pdf.New("Receipt " + rc.ReceiptNo)
	const left, right = 50.0, 545.0
	y := 60.0
	d.Text(left, y, pdf.Bold, 16, rc.SchoolName)
	if rc.SchoolAddress != "" {
		y += 16
		d.Text(left, y, pdf.Regular, 9, rc.SchoolAddress)
	}
	y += 28
	d.Text(left, y, pdf.Bold, 13, "FEE RECEIPT")
	d.TextRight(right, y, pdf.MonoBold, 10, "No. "+rc.ReceiptNo)
	y += 16
	d.TextRight(right, y, pdf.Mono, 10, "Date "+rc.PaidOn)
	y += 10
	d.Line(left, y, right, y, 0.8)

	y += 20
	name := strings.TrimSpace(rc.Student.FirstName + " " + rc.Student.LastName)
	d.Text(left, y, pdf.Regular, 10, "Student:")
	d.Text(left+80, y, pdf.Bold, 10, name)
	y += 15
	d.Text(left, y, pdf.Regular, 10, "Admission no.:")
	d.Text(left+80, y, pdf.Regular, 10, rc.Student.AdmissionNumber)
	if rc.Student.ClassName != "" {
		d.Text(left+260, y, pdf.Regular, 10, "Class: "+rc.Student.ClassName)
	}

	y += 25
	d.Rect(left, y-13, right-left, 18, 0.5)
	d.Text(left+6, y, pdf.Bold, 10, "#")
	d.Text(left+30, y, pdf.Bold, 10, "Fee")
	d.Text(left+280, y, pdf.Bold, 10, "Period")
	d.TextRight(right-6, y, pdf.MonoBold, 10, "Amount (Rs.)")
	for i, l := range rc.Lines {
		y += 18
		d.Text(left+6, y, pdf.Regular, 10, fmt.Sprintf("%d", i+1))
		d.Text(left+30, y, pdf.Regular, 10, l.FeeItem)
		d.Text(left+280, y, pdf.Regular, 10, l.Period)
		d.TextRight(right-6, y, pdf.Mono, 10, Money(l.Amount))
	}
	y += 8
	d.Line(left, y, right, y, 0.5)
	y += 16
	d.Text(left+280, y, pdf.Bold, 11, "Total")
	d.TextRight(right-6, y, pdf.MonoBold, 11, Money(rc.Total))
	for _, l := range pdf.Wrap(rc.AmountInWords, 90) {
		y += 16
		d.Text(left, y, pdf.Regular, 9, l)
	}

	y += 24
	mode := "Paid by: " + rc.Mode
	if rc.Reference != "" {
		mode += "  (ref. " + rc.Reference + ")"
	}
	d.Text(left, y, pdf.Regular, 10, mode)
	if rc.CollectedBy != "" {
		y += 15
		d.Text(left, y, pdf.Regular, 10, "Received by: "+rc.CollectedBy)
	}
	if rc.Status == "REVERSED" {
		y += 30
		d.Rect(left, y-16, right-left, 40, 1.5)
		d.Text(left+10, y, pdf.Bold, 14, "REVERSED - THIS RECEIPT IS NOT VALID")
		d.Text(left+10, y+16, pdf.Regular, 9, "Reason: "+rc.ReversalReason)
		y += 24
	}
	y += 40
	d.Text(left, y, pdf.Regular, 8, "This is a computer-generated receipt and needs no signature.")
	return d.Bytes()
}
