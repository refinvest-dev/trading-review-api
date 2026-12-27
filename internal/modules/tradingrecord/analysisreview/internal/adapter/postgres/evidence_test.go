package postgres

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisreview"
)

const (
	storedAllocations = `[{"allocationId":"a","recordId":"execution","action":"OPEN",` +
		`"allocatedQuantity":{"value":"0","sourceScale":3},"allocatedFee":{"amount":"0","currency":"BNB","sourceScale":8}},` +
		`{"allocationId":"b","recordId":"other","action":"CLOSE","allocatedQuantity":{"value":"1","sourceScale":0}}]`
	storedEvidence = `[{"allocationId":"a","evidenceRecordIds":["execution","fee","pnl"]},` +
		`{"allocationId":"b","evidenceRecordIds":["1","2","3"],"allocatedFee":{"amount":"7","currency":"BNB","sourceScale":0}}]`
	storedRow = `{"snapshotId":"row","coreArtifactId":"11","artifactRole":"TRADE_HISTORY","sourceRowNumber":2,` +
		`"sourceRowHash":"%s","dialect":"dialect","maskingPolicyVersion":"mask","maskedTradeId":"tra_1",` +
		`"maskedOrderId":"ord_1","allowlistedFields":[{"name":"Price","value":""}],"capturedAt":"2026-01-02T10:00:01Z"}`
)

// The published amounts are shown as they are: the supplement has one for "b" and it does not take the place.
func TestDecodeAllocationsFillsNothingIn(t *testing.T) {
	page, err := decodeAllocations([]byte(storedAllocations), []byte(storedEvidence))
	if err != nil || len(page) != 2 || page[0].ExecutionID != "execution" || page[0].ReportedPnl != nil ||
		page[0].Quantity != (contract.Quantity{Value: "0", SourceScale: 3}) ||
		*page[0].Fee != (contract.Money{Amount: "0", Currency: "BNB", SourceScale: 8}) || page[1].Fee != nil ||
		strings.Join(page[1].recordIDs, "") != "123" {
		t.Fatalf("%+v %v", page, err)
	}

	for _, change := range [][2]string{
		{`"allocationId":"a"`, `"allocationId":"c"`}, {`"allocationId":"b"`, `"allocationId":"a"`},
		{`"recordId":"other",`, ``}, {`"action":"CLOSE",`, ``}, {`,"allocatedQuantity":{"value":"1","sourceScale":0}`, ``},
		{`"value":"1"`, `"value":""`}, {`"amount":"0",`, ``}, {`"sourceScale":3`, `"sourceScale":-1`},
	} {
		changed := strings.Replace(storedAllocations, change[0], change[1], 1)
		if _, err := decodeAllocations([]byte(changed), []byte(storedEvidence)); changed == storedAllocations ||
			!errors.Is(err, contract.ErrIntegrity) {
			t.Fatal(change, err)
		}
	}
	if _, err := decodeAllocations([]byte(storedAllocations), []byte(`[]`)); !errors.Is(err, contract.ErrIntegrity) {
		t.Fatal("allocations without evidence", err)
	}
	// Both arrays in the same wrong order.
	reversed := func(text string) []byte {
		return []byte(strings.NewReplacer(`"allocationId":"a"`, `"allocationId":"z"`).Replace(text))
	}
	if _, err := decodeAllocations(reversed(storedAllocations), reversed(storedEvidence)); !errors.Is(err, contract.ErrIntegrity) {
		t.Fatal("allocations out of order", err)
	}
}

func TestAllocationHasItsThreeRecordsAndNoOther(t *testing.T) {
	stored := map[string]contract.DirectEvidence{}
	for _, one := range [][3]string{{"execution", executionRecord, "row-2"}, {"fee", feeRecord, "row-1"},
		{"pnl", reportedPnlRecord, "row-2"}, {"summary", summaryRecord, "row-3"}, {"execution-2", executionRecord, "row-2"}} {
		stored[one[0]] = contract.DirectEvidence{
			Record: contract.Record{ID: one[0], Type: one[1], RowID: one[2]}, Row: contract.SourceRow{ID: one[2]},
		}
	}
	attach := func(executionID string, ids ...string) (contract.AllocationEvidence, error) {
		allocation := pagedAllocation{recordIDs: ids}
		allocation.ExecutionID = executionID
		return allocation.AllocationEvidence, allocation.attach(stored)
	}

	whole := pagedAllocation{recordIDs: []string{"pnl", "fee", "execution"}}
	whole.ExecutionID = "execution"
	if err := whole.attach(stored); err != nil || len(whole.Records) != 3 || whole.Records[0].ID != "execution" ||
		whole.Records[1].ID != "fee" || whole.Records[2].ID != "pnl" || len(whole.Rows) != 2 ||
		whole.Rows[0].ID != "row-1" || whole.Rows[1].ID != "row-2" {
		t.Fatalf("%+v %v", whole, err)
	}
	for name, ids := range map[string][]string{
		"no PnL": {"execution", "fee"}, "a summary": {"execution", "fee", "summary"},
		"two executions": {"execution", "execution-2", "fee"}, "a fourth": {"execution", "fee", "pnl", "summary"},
	} {
		if _, err := attach("execution", ids...); !errors.Is(err, contract.ErrIntegrity) {
			t.Fatal(name, err)
		}
	}
	if _, err := attach("execution-2", "execution", "fee", "pnl"); !errors.Is(err, contract.ErrIntegrity) {
		t.Fatal("the execution of another allocation", err)
	}
}

func TestDecodeRecordAndSourceRowFillNothingIn(t *testing.T) {
	const record = `{"recordId":"r","recordType":"EXECUTION","occurredAt":"2026-01-02T10:00:01Z",` +
		`"price":{"value":"1.10","sourceScale":2},"sourceEvidenceSnapshotId":"row","sourceExecutionKey":"private"}`
	got, err := decodeRecord("r", "row", []byte(record))
	if err != nil || *got.OccurredAt != "2026-01-02T10:00:01Z" || got.OpenedAt != nil || got.ClosedAt != nil ||
		*got.Price != (contract.Quantity{Value: "1.10", SourceScale: 2}) {
		t.Fatalf("%+v %v", got, err)
	}
	for _, change := range [][2]string{{`"r"`, `"s"`}, {`"EXECUTION"`, `""`}, {`"row"`, `"other"`}, {`"1.10"`, `""`},
		{`,"sourceScale":2`, ``}} {
		if _, err := decodeRecord("r", "row", []byte(strings.Replace(record, change[0], change[1], 1))); !errors.Is(err,
			contract.ErrIntegrity) {
			t.Fatal(change, err)
		}
	}

	valid := fmt.Sprintf(storedRow, strings.Repeat("a", 64))
	row, err := decodeSourceRow("row", "11", []byte(valid))
	if err != nil || *row.MaskedTradeID != "tra_1" || *row.MaskedOrderID != "ord_1" || row.Number != 2 ||
		len(row.Fields) != 1 || row.Fields[0] != (contract.SourceField{Name: "Price"}) {
		t.Fatalf("%+v %v", row, err)
	}
	// Numbers in the clear are refused rather than shown.
	for _, change := range [][2]string{
		{`"row"`, `"other"`}, {`"11"`, `"12"`}, {`"TRADE_HISTORY"`, `""`}, {`"sourceRowNumber":2`, `"sourceRowNumber":0`},
		{`"aaaa`, `"AAAA`}, {`"dialect":"dialect"`, `"dialect":""`}, {`"mask"`, `""`}, {`"tra_1"`, `"123456"`},
		{`"tra_1"`, `"ord_1"`}, {`"ord_1"`, `"123456"`}, {`"ord_1"`, `""`}, {`"name":"Price"`, `"name":""`},
		{`,"value":""`, ``}, {`"value":""`, `"value":1`}, {`[{"name":"Price","value":""}]`, `null`},
		{`"2026-01-02T10:00:01Z"`, `""`},
	} {
		changed := strings.Replace(valid, change[0], change[1], 1)
		if _, err := decodeSourceRow("row", "11", []byte(changed)); changed == valid || !errors.Is(err, contract.ErrIntegrity) {
			t.Fatal(change, err)
		}
	}
}
