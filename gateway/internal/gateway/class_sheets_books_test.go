package gateway

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// reviewedTable is a reviewed table's file (classes/<app>.json), as these
// tests read it.
type reviewedTable struct {
	Tools []struct {
		Name  string `json:"name"`
		Class Class  `json:"class"`
		Why   string `json:"why"`
	} `json:"tools"`
}

type reviewedRow struct {
	name  string
	class Class
	does  string
}

// tableCase is one app's reviewed table and what pins it:
//   - plain: the only rows the table proves a plain write (each adds or
//     changes how things look, reaches no one and can be undone), so a row
//     lowered to write from any class is caught;
//   - closed: rows the table says write whose names carry no verb KIFF's
//     universal rule knows (VALUES_GET, a read; FORMAT_CELL, a write): on the
//     universal classes they stay closed as unknown, and the table changes
//     nothing there until the rule reads their verbs;
//   - counts: the rows per class, so a row moved between classes is caught;
//   - reviewed: rows the reviewer classed above the rules alone, with what
//     the call does that its name doesn't say.
type tableCase struct {
	app, label, prefix string
	tools              int
	plain, closed      []string
	counts             map[Class]int
	reviewed           []reviewedRow
}

var sheetsAndBooks = []tableCase{
	{
		app: "googlesheets", label: "Google Sheets", prefix: "GOOGLESHEETS_", tools: 50,
		plain: []string{
			"GOOGLESHEETS_ADD_SHEET", "GOOGLESHEETS_APPEND_DIMENSION", "GOOGLESHEETS_CREATE_CHART",
			"GOOGLESHEETS_CREATE_GOOGLE_SHEET1", "GOOGLESHEETS_CREATE_SPREADSHEET_COLUMN", "GOOGLESHEETS_CREATE_SPREADSHEET_ROW",
			"GOOGLESHEETS_INSERT_DIMENSION", "GOOGLESHEETS_MOVE_CHART", "GOOGLESHEETS_SET_BASIC_FILTER",
			"GOOGLESHEETS_SET_DATA_VALIDATION_RULE", "GOOGLESHEETS_UPDATE_CHART", "GOOGLESHEETS_UPDATE_DIMENSION_PROPERTIES",
			"GOOGLESHEETS_UPDATE_SHEET_PROPERTIES", "GOOGLESHEETS_UPDATE_SPREADSHEET_PROPERTIES",
		},
		closed: []string{
			"GOOGLESHEETS_AGGREGATE_COLUMN_DATA", "GOOGLESHEETS_AUTO_RESIZE_DIMENSIONS",
			"GOOGLESHEETS_BATCH_GET", "GOOGLESHEETS_CLEAR_BASIC_FILTER",
			"GOOGLESHEETS_FORMAT_CELL", "GOOGLESHEETS_MUTATE_CONDITIONAL_FORMAT_RULES",
			"GOOGLESHEETS_SPREADSHEETS_VALUES_BATCH_GET_BY_DATA_FILTER", "GOOGLESHEETS_VALUES_GET",
		},
		counts: map[Class]int{ClassRead: 11, ClassWrite: 22, ClassIrreversible: 11, ClassDelete: 6, ClassMoney: 0},
		reviewed: []reviewedRow{
			{"GOOGLESHEETS_BATCH_CLEAR_VALUES_BY_DATA_FILTER", ClassDelete, "clears every range its filters match"},
			{"GOOGLESHEETS_BATCH_UPDATE_VALUES_BY_DATA_FILTER", ClassIrreversible, "writes over every range its filters match"},
			{"GOOGLESHEETS_CLEAR_VALUES", ClassDelete, "clears a range's values"},
			{"GOOGLESHEETS_FIND_REPLACE", ClassIrreversible, "overwrites every matching cell"},
			{"GOOGLESHEETS_MOVE_SPREADSHEET_TO_FOLDER", ClassIrreversible, "takes on the folder's sharing"},
			{"GOOGLESHEETS_SORT_RANGE", ClassIrreversible, "overwrites the rows' order"},
			{"GOOGLESHEETS_SPREADSHEETS_SHEETS_COPY_TO", ClassIrreversible, "copies a tab into another, maybe shared, spreadsheet"},
			{"GOOGLESHEETS_SPREADSHEETS_VALUES_APPEND", ClassIrreversible, "overwrites the cells it writes to by default"},
			{"GOOGLESHEETS_SPREADSHEETS_VALUES_BATCH_CLEAR", ClassDelete, "clears several ranges' values"},
			{"GOOGLESHEETS_UPDATE_VALUES_BATCH", ClassIrreversible, "writes over several ranges"},
			{"GOOGLESHEETS_UPSERT_ROWS", ClassIrreversible, "overwrites the rows its key matches"},
			{"GOOGLESHEETS_VALUES_UPDATE", ClassIrreversible, "writes over a range"},
		},
	},
	{
		app: "quickbooks", label: "QuickBooks", prefix: "QUICKBOOKS_", tools: 114,
		plain: []string{
			"QUICKBOOKS_CREATE_ACCOUNT", "QUICKBOOKS_CREATE_CLASS", "QUICKBOOKS_CREATE_CUSTOMER",
			"QUICKBOOKS_CREATE_EMPLOYEE", "QUICKBOOKS_CREATE_ITEM", "QUICKBOOKS_CREATE_TAXSERVICE_TAXCODE",
			"QUICKBOOKS_CREATE_TAX_AGENCY", "QUICKBOOKS_CREATE_TIME_ACTIVITY", "QUICKBOOKS_CREATE_VENDOR",
			"QUICKBOOKS_UPDATE_DEPARTMENT", "QUICKBOOKS_UPDATE_TERM",
		},
		closed: []string{
			"QUICKBOOKS_CUSTOMER_BALANCE_DETAIL", "QUICKBOOKS_CUSTOMER_BALANCE_REPORT",
			"QUICKBOOKS_VENDOR_BALANCE_DETAIL", "QUICKBOOKS_VENDOR_BALANCE_REPORT",
		},
		counts: map[Class]int{ClassRead: 58, ClassWrite: 15, ClassIrreversible: 8, ClassDelete: 1, ClassMoney: 32},
		reviewed: []reviewedRow{
			{"QUICKBOOKS_CREATE_BANK_ACCOUNT", ClassMoney, "stores a bank account that can be debited"},
			{"QUICKBOOKS_CREATE_BILL", ClassMoney, "records what the company owes a vendor"},
			{"QUICKBOOKS_CREATE_CREDIT_MEMO", ClassMoney, "credits a customer"},
			{"QUICKBOOKS_CREATE_ESTIMATE", ClassIrreversible, "states prices a customer can accept"},
			{"QUICKBOOKS_CREATE_INVOICE", ClassMoney, "bills the customer at once: QuickBooks has no draft"},
			{"QUICKBOOKS_CREATE_JOURNAL_ENTRY", ClassMoney, "moves amounts between the books' accounts"},
			{"QUICKBOOKS_CREATE_PURCHASE", ClassMoney, "records money spent"},
			{"QUICKBOOKS_CREATE_PURCHASE_ORDER", ClassIrreversible, "orders from a vendor at stated prices"},
			{"QUICKBOOKS_CREATE_SALES_RECEIPT", ClassMoney, "records a sale paid"},
			{"QUICKBOOKS_CREATE_VENDOR_CREDIT", ClassMoney, "lowers what the company owes a vendor"},
			{"QUICKBOOKS_DELETE_BANK_ACCOUNT", ClassMoney, "removes a payment instrument"},
			{"QUICKBOOKS_EXECUTE_BATCH_OPERATION", ClassMoney, "runs any operation, payments included"},
			{"QUICKBOOKS_GET_ATTACHABLE", ClassIrreversible, "answers a temporary download link anyone can open"},
			{"QUICKBOOKS_QUERY_ATTACHABLE", ClassIrreversible, "answers temporary download links anyone can open"},
			{"QUICKBOOKS_UPDATE_ATTACHABLE", ClassIrreversible, "can send a file out with a transaction's email"},
			{"QUICKBOOKS_UPDATE_COMPANY_INFO", ClassIrreversible, "sets the address customers write to"},
			{"QUICKBOOKS_UPDATE_FULL_INVOICE", ClassMoney, "changes what the customer is billed"},
			{"QUICKBOOKS_UPDATE_PREFERENCES", ClassIrreversible, "multicurrency can't be turned off"},
			{"QUICKBOOKS_UPDATE_SPARSE_INVOICE", ClassMoney, "changes what the customer is billed"},
		},
	},
}

func readReviewedTable(t *testing.T, app string) reviewedTable {
	t.Helper()
	raw, err := os.ReadFile("classes/" + app + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var f reviewedTable
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// KIFF's class for each Google Sheets and QuickBooks tool is the reviewer's
// on today's classes or on the universal ones, and never lower on either.
// A query_ read is a read only on the universal classes (markedRead), so its
// row equals the universal class; every other row equals today's. planque's
// read_only stands in for the vendor's hint: true only for the file's reads.
func TestKIFFClassesSheetsAndBooksAsTheReviewerDoes(t *testing.T) {
	for _, tc := range sheetsAndBooks {
		f := readReviewedTable(t, tc.app)
		if len(f.Tools) != tc.tools {
			t.Fatalf("%s: the file has %d tools, the catalog %d", tc.label, len(f.Tools), tc.tools)
		}
		seen := map[string]bool{}
		for _, tool := range f.Tools {
			if seen[tool.Name] {
				t.Errorf("%s is in the file twice", tool.Name)
			}
			seen[tool.Name] = true
			if !strings.HasPrefix(tool.Name, tc.prefix) || strings.TrimSpace(tool.Why) == "" {
				t.Errorf("%s: a row names a catalog tool and says why", tool.Name)
			}
			ro := tool.Class == ClassRead
			today := Classify(ClassedTool{App: tc.app, Name: tool.Name, ReadOnly: ro})
			universal := Classify(ClassedTool{App: tc.app, Name: tool.Name, ReadOnly: ro, Universal: true})
			if today != tool.Class && universal != tool.Class {
				t.Errorf("%s: KIFF says %s today and %s on the universal classes, the reviewer %s", tool.Name, today, universal, tool.Class)
			}
			if classRank[today] < classRank[tool.Class] && universal != tool.Class || classRank[universal] < classRank[tool.Class] {
				t.Errorf("%s: under the reviewer's %s (today %s, universal %s)", tool.Name, tool.Class, today, universal)
			}
		}
	}
}

func TestTheSheetsAndBooksTablesKeepTheirReviewedClasses(t *testing.T) {
	for _, tc := range sheetsAndBooks {
		f := readReviewedTable(t, tc.app)
		by := map[string]Class{}
		counts := map[Class]int{}
		for _, tool := range f.Tools {
			by[tool.Name] = tool.Class
			counts[tool.Class]++
			if tool.Class == ClassWrite && !slices.Contains(tc.plain, tool.Name) && !slices.Contains(tc.closed, tool.Name) {
				t.Errorf("%s is a plain write in the file, and no review says so", tool.Name)
			}
		}
		for _, n := range tc.plain {
			if by[n] != ClassWrite {
				t.Errorf("%s: %q, want write", n, by[n])
			}
			// On the path a managed call takes, a proved plain write is a
			// write, reviewed: the table's row is what lifts "unproved".
			if c, why := (realTool{tc.app, n, "a plain write"}).managed().ClassBy(); c != ClassWrite || why != "" {
				t.Errorf("%s served: %s by %q, want a reviewed write", n, c, why)
			}
		}
		for _, n := range tc.closed {
			if by[n] != ClassWrite {
				t.Errorf("%s: %q, want write (closed as unknown on the universal classes)", n, by[n])
			}
			// Served closed as unknown, as before the table: a write row
			// never lowers it, and never makes it reviewed.
			if c, why := (realTool{tc.app, n, "no verb the rule knows"}).managed().ClassBy(); c != ClassIrreversible || why != ClassByUnknown {
				t.Errorf("%s served: %s by %q, want irreversible by unknown", n, c, why)
			}
		}
		for c, want := range tc.counts {
			if counts[c] != want {
				t.Errorf("%s %s rows: %d, want %d", tc.label, c, counts[c], want)
			}
		}
		for _, r := range tc.reviewed {
			if by[r.name] != r.class {
				t.Errorf("%s (%s): %q, want %s", r.name, r.does, by[r.name], r.class)
			}
			// On the path a managed call takes, the table's row is the
			// class, reviewed, and never the unproved write's.
			tool := realTool{tc.app, r.name, r.does}.managed()
			if c, why := tool.ClassBy(); c != r.class || why == ClassByUnproved {
				t.Errorf("%s served: %s by %q, want %s", r.name, c, why, r.class)
			}
		}
	}
}
