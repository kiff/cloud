package gateway

import (
	"slices"
	"testing"
)

type reviewedRow struct {
	name  string
	class Class
	does  string
}

// tableCase is one app's reviewed table and what pins it:
//   - plain: the only rows the table proves a plain write (each adds or
//     changes how things look, reaches no one and can be undone), so a row
//     lowered to write from any class is caught;
//   - closed: plain rows whose names carry no verb KIFF's universal rule
//     knows (AGGREGATE_COLUMN_DATA, a read whose calls the connection service
//     doesn't name; FORMAT_CELL, a write): they stay closed as
//     unknown, and the table changes nothing there until the rule reads
//     their verbs;
//   - counts: the rows per class, so a row moved between classes is caught;
//   - reviewed: rows the reviewer classed above the rules alone, with what
//     the call does that its name doesn't say.
type tableCase struct {
	app, label, file string
	tools            int
	plain, closed    []string
	counts           map[Class]int
	reviewed         []reviewedRow
}

var sheetsAndBooks = []tableCase{
	{
		app: "googlesheets", label: "Google Sheets", file: "classes/googlesheets.json", tools: 50,
		plain: []string{
			"GOOGLESHEETS_ADD_SHEET", "GOOGLESHEETS_APPEND_DIMENSION", "GOOGLESHEETS_CREATE_CHART",
			"GOOGLESHEETS_CREATE_SPREADSHEET_COLUMN", "GOOGLESHEETS_CREATE_SPREADSHEET_ROW",
			"GOOGLESHEETS_INSERT_DIMENSION", "GOOGLESHEETS_MOVE_CHART",
			"GOOGLESHEETS_UPDATE_CHART", "GOOGLESHEETS_UPDATE_DIMENSION_PROPERTIES",
			"GOOGLESHEETS_UPDATE_SPREADSHEET_PROPERTIES",
		},
		closed: []string{
			"GOOGLESHEETS_AGGREGATE_COLUMN_DATA", "GOOGLESHEETS_AUTO_RESIZE_DIMENSIONS",
			"GOOGLESHEETS_FORMAT_CELL",
		},
		counts: map[Class]int{ClassRead: 11, ClassWrite: 13, ClassIrreversible: 8, ClassDelete: 18, ClassMoney: 0},
		reviewed: []reviewedRow{
			{"GOOGLESHEETS_BATCH_GET", ClassIrreversible, "only reads cells; held by review"},
			{"GOOGLESHEETS_SPREADSHEETS_VALUES_BATCH_GET_BY_DATA_FILTER", ClassIrreversible, "only reads cells; held by review"},
			{"GOOGLESHEETS_VALUES_GET", ClassIrreversible, "only reads cells; held by review"},
			{"GOOGLESHEETS_BATCH_CLEAR_VALUES_BY_DATA_FILTER", ClassDelete, "clears every range its filters match"},
			{"GOOGLESHEETS_BATCH_UPDATE_VALUES_BY_DATA_FILTER", ClassDelete, "writes over every range its filters match"},
			{"GOOGLESHEETS_CLEAR_BASIC_FILTER", ClassDelete, "takes off the filter the owner set"},
			{"GOOGLESHEETS_CLEAR_VALUES", ClassDelete, "clears a range's values"},
			{"GOOGLESHEETS_CREATE_GOOGLE_SHEET1", ClassIrreversible, "can make the file in a shared folder"},
			{"GOOGLESHEETS_EXPORT_DRIVE_FILE", ClassIrreversible, "a copy leaves the spreadsheet's sharing"},
			{"GOOGLESHEETS_FIND_REPLACE", ClassDelete, "overwrites every matching cell"},
			{"GOOGLESHEETS_MOVE_SPREADSHEET_TO_FOLDER", ClassIrreversible, "takes on the folder's sharing"},
			{"GOOGLESHEETS_MUTATE_CONDITIONAL_FORMAT_RULES", ClassDelete, "can delete a colouring rule"},
			{"GOOGLESHEETS_SET_BASIC_FILTER", ClassDelete, "replaces the filter the owner set"},
			{"GOOGLESHEETS_SET_DATA_VALIDATION_RULE", ClassDelete, "replaces or clears a range's validation"},
			{"GOOGLESHEETS_SORT_RANGE", ClassDelete, "overwrites the rows' order"},
			{"GOOGLESHEETS_SPREADSHEETS_SHEETS_COPY_TO", ClassIrreversible, "copies a tab into another, maybe shared, spreadsheet"},
			{"GOOGLESHEETS_SPREADSHEETS_VALUES_APPEND", ClassDelete, "overwrites the cells it writes to by default"},
			{"GOOGLESHEETS_SPREADSHEETS_VALUES_BATCH_CLEAR", ClassDelete, "clears several ranges' values"},
			{"GOOGLESHEETS_UPDATE_SHEET_PROPERTIES", ClassDelete, "fewer rows or columns cut off their values"},
			{"GOOGLESHEETS_UPDATE_VALUES_BATCH", ClassDelete, "writes over several ranges"},
			{"GOOGLESHEETS_UPSERT_ROWS", ClassDelete, "overwrites the rows its key matches"},
			{"GOOGLESHEETS_VALUES_UPDATE", ClassDelete, "writes over a range"},
		},
	},
	{
		app: "quickbooks", label: "QuickBooks", file: "classes/quickbooks.json", tools: 114,
		plain: []string{
			"QUICKBOOKS_CREATE_CLASS", "QUICKBOOKS_CREATE_EMPLOYEE", "QUICKBOOKS_CREATE_TAXSERVICE_TAXCODE",
			"QUICKBOOKS_CREATE_TAX_AGENCY", "QUICKBOOKS_CREATE_TIME_ACTIVITY",
			"QUICKBOOKS_UPDATE_DEPARTMENT", "QUICKBOOKS_UPDATE_TERM",
		},
		closed: []string{
			"QUICKBOOKS_CUSTOMER_BALANCE_DETAIL", "QUICKBOOKS_CUSTOMER_BALANCE_REPORT",
			"QUICKBOOKS_VENDOR_BALANCE_DETAIL", "QUICKBOOKS_VENDOR_BALANCE_REPORT",
		},
		counts: map[Class]int{ClassRead: 42, ClassWrite: 11, ClassIrreversible: 23, ClassDelete: 2, ClassMoney: 36},
		reviewed: []reviewedRow{
			{"QUICKBOOKS_CREATE_ACCOUNT", ClassMoney, "can post an opening balance"},
			{"QUICKBOOKS_CREATE_BANK_ACCOUNT", ClassMoney, "stores a bank account that can be debited"},
			{"QUICKBOOKS_CREATE_BILL", ClassMoney, "records what the company owes a vendor"},
			{"QUICKBOOKS_CREATE_CREDIT_MEMO", ClassMoney, "credits a customer"},
			{"QUICKBOOKS_CREATE_CUSTOMER", ClassMoney, "can post an opening balance owed"},
			{"QUICKBOOKS_CREATE_ESTIMATE", ClassIrreversible, "states prices a customer can accept"},
			{"QUICKBOOKS_CREATE_INVOICE", ClassMoney, "bills the customer at once: QuickBooks has no draft"},
			{"QUICKBOOKS_CREATE_ITEM", ClassMoney, "a stocked item posts its value"},
			{"QUICKBOOKS_CREATE_JOURNAL_ENTRY", ClassMoney, "moves amounts between the books' accounts"},
			{"QUICKBOOKS_CREATE_PURCHASE", ClassMoney, "records money spent"},
			{"QUICKBOOKS_CREATE_PURCHASE_ORDER", ClassIrreversible, "orders from a vendor at stated prices"},
			{"QUICKBOOKS_CREATE_SALES_RECEIPT", ClassMoney, "records a sale paid"},
			{"QUICKBOOKS_CREATE_VENDOR", ClassMoney, "can post an opening balance owed to it"},
			{"QUICKBOOKS_CREATE_VENDOR_CREDIT", ClassMoney, "lowers what the company owes a vendor"},
			{"QUICKBOOKS_DELETE_BANK_ACCOUNT", ClassMoney, "removes a payment instrument"},
			{"QUICKBOOKS_EXECUTE_BATCH_OPERATION", ClassMoney, "runs any operation, payments included"},
			{"QUICKBOOKS_GET_ATTACHABLE", ClassIrreversible, "answers a temporary download link anyone can open"},
			{"QUICKBOOKS_GET_CHANGED_ENTITIES", ClassIrreversible, "its change feed can list attachments with their links"},
			{"QUICKBOOKS_QUERY_ATTACHABLE", ClassIrreversible, "answers temporary download links anyone can open"},
			{"QUICKBOOKS_QUERY_BILLS", ClassIrreversible, "a free query can select attachments and their links"},
			{"QUICKBOOKS_QUERY_ENTITIES", ClassIrreversible, "a free query can select attachments and their links"},
			{"QUICKBOOKS_SEND_CREDIT_MEMO", ClassIrreversible, "emails the customer"},
			{"QUICKBOOKS_UPDATE_ATTACHABLE", ClassIrreversible, "can send a file out with a transaction's email"},
			{"QUICKBOOKS_UPDATE_COMPANY_INFO", ClassIrreversible, "sets the address customers write to"},
			{"QUICKBOOKS_UPDATE_FULL_INVOICE", ClassMoney, "changes what the customer is billed"},
			{"QUICKBOOKS_UPDATE_PREFERENCES", ClassDelete, "multicurrency can't be turned off"},
			{"QUICKBOOKS_UPDATE_SPARSE_INVOICE", ClassMoney, "changes what the customer is billed"},
		},
	},
}

// Each table holds to its review: every catalog tool once, each row's class
// the one its stated effect (does) gives, with a reason; the plain writes
// exactly those listed (proved, or closed by their verb); the rows per class
// as counted.
func TestTheSheetsAndBooksTablesKeepTheirReview(t *testing.T) {
	for _, tc := range sheetsAndBooks {
		checkClassTable(t, tc.file, tc.app, tc.tools, slices.Concat(tc.plain, tc.closed), tc.counts)
	}
}

// Every row as the managed route serves it, with planque's read-only mark on
// the rows the table reads: never lower than its row. A proved plain write is
// served as a reviewed write; a closed one stays irreversible as unknown; a
// row the reviewer raised is served at its class, never as the unproved write.
func TestTheSheetsAndBooksTablesAreServedAsReviewed(t *testing.T) {
	for _, tc := range sheetsAndBooks {
		_, rows := classTableRows(t, tc.file)
		for _, row := range rows {
			tool := realTool{tc.app, row.Name, row.Does}.managed()
			tool.ReadOnly = row.Class == ClassRead
			if c, _ := tool.ClassBy(); classRank[c] < classRank[row.Class] {
				t.Errorf("%s served %s, under its row's %s", row.Name, c, row.Class)
			}
		}
		for _, n := range tc.plain {
			if c, why := (realTool{tc.app, n, "a plain write"}).managed().ClassBy(); c != ClassWrite || why != "" {
				t.Errorf("%s served: %s by %q, want a reviewed write", n, c, why)
			}
		}
		for _, n := range tc.closed {
			// A plain row never lowers it, and never makes it reviewed.
			if c, why := (realTool{tc.app, n, "no verb the rule knows"}).managed().ClassBy(); c != ClassIrreversible || why != ClassByUnknown {
				t.Errorf("%s served: %s by %q, want irreversible by unknown", n, c, why)
			}
		}
		for _, r := range tc.reviewed {
			if c, why := (realTool{tc.app, r.name, r.does}).managed().ClassBy(); c != r.class || why == ClassByUnproved {
				t.Errorf("%s (%s) served: %s by %q, want %s", r.name, r.does, c, why, r.class)
			}
		}
	}
}

// A QuickBooks read that takes a free query, or the change feed's free list
// of entities, can reach Attachable and answer its download links, which
// anyone holding one can open: never a read, however it's named.
func TestAQuickBooksFreeQueryIsNeverARead(t *testing.T) {
	_, rows := classTableRows(t, "classes/quickbooks.json")
	by := map[string]Class{}
	for _, row := range rows {
		by[row.Name] = row.Class
	}
	for _, n := range []string{
		"QUICKBOOKS_LIST_DEPARTMENTS", "QUICKBOOKS_QUERY_ACCOUNT", "QUICKBOOKS_QUERY_ACCOUNTS", "QUICKBOOKS_QUERY_ATTACHABLE",
		"QUICKBOOKS_QUERY_BILLS", "QUICKBOOKS_QUERY_CUSTOMERS", "QUICKBOOKS_QUERY_ENTITIES", "QUICKBOOKS_QUERY_ESTIMATES",
		"QUICKBOOKS_QUERY_INVOICES", "QUICKBOOKS_QUERY_ITEMS", "QUICKBOOKS_QUERY_PAYMENTS", "QUICKBOOKS_QUERY_VENDORS",
		"QUICKBOOKS_GET_CHANGED_ENTITIES",
	} {
		if !by[n].Gated() {
			t.Errorf("%s: %q in the table, want irreversible or worse", n, by[n])
		}
		tool := realTool{"quickbooks", n, "a free query"}.managed()
		tool.ReadOnly = true // as planque marks it
		if c, _ := tool.ClassBy(); !c.Gated() {
			t.Errorf("%s served %s, want irreversible or worse", n, c)
		}
	}
}

// Writing over cells' values takes out what was there, so it's a delete, as
// clearing them is, in every reviewed table: never an irreversible write.
func TestASheetsOverwriteIsADelete(t *testing.T) {
	_, rows := classTableRows(t, "classes/googlesheets.json")
	by := map[string]string{}
	for _, row := range rows {
		by[row.Name] = row.Does
	}
	for _, n := range []string{
		"GOOGLESHEETS_VALUES_UPDATE", "GOOGLESHEETS_UPDATE_VALUES_BATCH", "GOOGLESHEETS_BATCH_UPDATE_VALUES_BY_DATA_FILTER",
		"GOOGLESHEETS_SPREADSHEETS_VALUES_APPEND", "GOOGLESHEETS_UPSERT_ROWS", "GOOGLESHEETS_FIND_REPLACE", "GOOGLESHEETS_SORT_RANGE",
	} {
		if by[n] != "takes_out" {
			t.Errorf("%s: does %q, want takes_out", n, by[n])
		}
		if c, _ := (realTool{"googlesheets", n, "overwrites cells"}).managed().ClassBy(); c != ClassDelete {
			t.Errorf("%s served %s, want delete", n, c)
		}
	}
}
