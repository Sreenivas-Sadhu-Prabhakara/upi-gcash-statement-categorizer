package categorize

// The starting chart of accounts and the keyword rules shipped with the tool.
//
// None of this is anybody's standard. It is a plain list of the heads a small
// shop's books usually carry, in names an accountant will recognise, so that
// the first import lands somewhere sensible instead of entirely in Suspense.
// Every head can be renamed, re-kinded or deleted, and every starter rule can
// be edited or removed. Nothing here is a tax classification: which head is
// allowable against which income is a question for the owner's accountant.

// DefaultCategories is the chart of accounts a new book starts with.
func DefaultCategories() []Category {
	return []Category{
		{"Sales", Income},
		{"Other Income", Income},
		{"Interest Income", Income},

		{"Purchases", Expense},
		{"Rent", Expense},
		{"Salaries and Wages", Expense},
		{"Statutory Contributions", Expense},
		{"Electricity and Water", Expense},
		{"Telephone and Internet", Expense},
		{"Fuel and Travel", Expense},
		{"Freight and Courier", Expense},
		{"Packing Material", Expense},
		{"Repairs and Maintenance", Expense},
		{"Printing and Stationery", Expense},
		{"Advertising", Expense},
		{"Professional Fees", Expense},
		{"Insurance", Expense},
		{"Bank Charges", Expense},
		{"Commission Paid", Expense},
		{"Miscellaneous Expenses", Expense},

		{"Capital Introduced", BalanceSheet},
		{"Drawings", BalanceSheet},
		{"Loan Received", BalanceSheet},
		{"Loan Repayment", BalanceSheet},
		{"Taxes Paid", BalanceSheet},
		{"Equipment Purchase", BalanceSheet},

		{"Cash Withdrawn", Contra},
		{"Cash Deposited", Contra},
		{"Own Account Transfer", Contra},
	}
}

type starter struct {
	keyword   string
	direction Direction
	category  string
}

// starterRules are keyword rules for the narration words that Indian and
// Philippine bank, UPI and wallet statements actually print. A rule matches
// when its words appear in the description in that order, next to each other,
// so "BANK CHARGES" does not fire on "CHARGES" alone. Where two rules match,
// the longer keyword wins, and a rule the owner wrote beats a starter.
//
// Company and utility names are here only because they are what a statement
// says; the tool neither endorses them nor connects to any of them.
var starterRules = []starter{
	// money in
	{"CASH DEPOSIT", In, "Cash Deposited"},
	{"CASH DEP", In, "Cash Deposited"},
	{"CDM", In, "Cash Deposited"},
	{"INTEREST", In, "Interest Income"},
	{"INT PD", In, "Interest Income"},
	{"CAPITAL", In, "Capital Introduced"},
	{"LOAN DISBURSEMENT", In, "Loan Received"},
	{"LOAN CREDIT", In, "Loan Received"},
	{"AMAZON", In, "Sales"},
	{"FLIPKART", In, "Sales"},
	{"MEESHO", In, "Sales"},
	{"SWIGGY", In, "Sales"},
	{"ZOMATO", In, "Sales"},
	{"SHOPEE", In, "Sales"},
	{"LAZADA", In, "Sales"},
	{"GRABFOOD", In, "Sales"},
	{"FOODPANDA", In, "Sales"},
	{"RAZORPAY", In, "Sales"},
	{"PAYMONGO", In, "Sales"},
	{"SETTLEMENT", In, "Sales"},
	{"POS SETTLEMENT", In, "Sales"},

	// money out — people and premises
	{"SALARY", Out, "Salaries and Wages"},
	{"SALARIES", Out, "Salaries and Wages"},
	{"WAGES", Out, "Salaries and Wages"},
	{"PAYROLL", Out, "Salaries and Wages"},
	{"BONUS", Out, "Salaries and Wages"},
	{"EPF", Out, "Statutory Contributions"},
	{"ESIC", Out, "Statutory Contributions"},
	{"PF CONTRIBUTION", Out, "Statutory Contributions"},
	{"SSS", Out, "Statutory Contributions"},
	{"PHILHEALTH", Out, "Statutory Contributions"},
	{"PAG IBIG", Out, "Statutory Contributions"},
	{"HDMF", Out, "Statutory Contributions"},
	{"RENT", Out, "Rent"},
	{"LEASE", Out, "Rent"},

	// money out — utilities
	{"ELECTRICITY", Out, "Electricity and Water"},
	{"MERALCO", Out, "Electricity and Water"},
	{"BESCOM", Out, "Electricity and Water"},
	{"MSEDCL", Out, "Electricity and Water"},
	{"TNEB", Out, "Electricity and Water"},
	{"WATER BILL", Out, "Electricity and Water"},
	{"MAYNILAD", Out, "Electricity and Water"},
	{"MANILA WATER", Out, "Electricity and Water"},
	{"BWSSB", Out, "Electricity and Water"},
	{"LPG", Out, "Electricity and Water"},

	// money out — telecom
	{"AIRTEL", Out, "Telephone and Internet"},
	{"JIO", Out, "Telephone and Internet"},
	{"VODAFONE", Out, "Telephone and Internet"},
	{"VI RECHARGE", Out, "Telephone and Internet"},
	{"BSNL", Out, "Telephone and Internet"},
	{"ACT FIBERNET", Out, "Telephone and Internet"},
	{"PLDT", Out, "Telephone and Internet"},
	{"GLOBE TELECOM", Out, "Telephone and Internet"},
	{"CONVERGE", Out, "Telephone and Internet"},
	{"SKY CABLE", Out, "Telephone and Internet"},
	{"BROADBAND", Out, "Telephone and Internet"},
	{"RECHARGE", Out, "Telephone and Internet"},

	// money out — moving things and people
	{"PETROL", Out, "Fuel and Travel"},
	{"DIESEL", Out, "Fuel and Travel"},
	{"FUEL", Out, "Fuel and Travel"},
	{"INDIAN OIL", Out, "Fuel and Travel"},
	{"IOCL", Out, "Fuel and Travel"},
	{"BHARAT PETROLEUM", Out, "Fuel and Travel"},
	{"HPCL", Out, "Fuel and Travel"},
	{"PETRON", Out, "Fuel and Travel"},
	{"CALTEX", Out, "Fuel and Travel"},
	{"SHELL", Out, "Fuel and Travel"},
	{"FASTAG", Out, "Fuel and Travel"},
	{"UBER", Out, "Fuel and Travel"},
	{"OLA", Out, "Fuel and Travel"},
	{"GRAB", Out, "Fuel and Travel"},
	{"IRCTC", Out, "Fuel and Travel"},
	{"DELHIVERY", Out, "Freight and Courier"},
	{"DTDC", Out, "Freight and Courier"},
	{"BLUE DART", Out, "Freight and Courier"},
	{"COURIER", Out, "Freight and Courier"},
	{"SHIPROCKET", Out, "Freight and Courier"},
	{"LBC EXPRESS", Out, "Freight and Courier"},
	{"J T EXPRESS", Out, "Freight and Courier"},
	{"FREIGHT", Out, "Freight and Courier"},
	{"TRANSPORT", Out, "Freight and Courier"},

	// money out — running the shop
	{"PACKING", Out, "Packing Material"},
	{"CARTON", Out, "Packing Material"},
	{"REPAIR", Out, "Repairs and Maintenance"},
	{"SERVICING", Out, "Repairs and Maintenance"},
	{"AMC", Out, "Repairs and Maintenance"},
	{"PRINTING", Out, "Printing and Stationery"},
	{"STATIONERY", Out, "Printing and Stationery"},
	{"XEROX", Out, "Printing and Stationery"},
	{"FACEBOOK ADS", Out, "Advertising"},
	{"META PLATFORMS", Out, "Advertising"},
	{"GOOGLE ADS", Out, "Advertising"},
	{"ADVERTISEMENT", Out, "Advertising"},
	{"AUDIT FEE", Out, "Professional Fees"},
	{"CONSULTANCY", Out, "Professional Fees"},
	{"LEGAL FEE", Out, "Professional Fees"},
	{"INSURANCE", Out, "Insurance"},
	{"LIC OF INDIA", Out, "Insurance"},
	{"COMMISSION", Out, "Commission Paid"},

	// money out — the bank's own entries
	{"BANK CHARGES", Out, "Bank Charges"},
	{"SERVICE CHARGE", Out, "Bank Charges"},
	{"SMS CHARGE", Out, "Bank Charges"},
	{"ATM DECLINE", Out, "Bank Charges"},
	{"ANNUAL FEE", Out, "Bank Charges"},
	{"MIN BAL", Out, "Bank Charges"},
	{"AMB CHARGES", Out, "Bank Charges"},
	{"GST ON", Out, "Bank Charges"},
	{"PROCESSING FEE", Out, "Bank Charges"},
	{"CHEQUE RETURN", Out, "Bank Charges"},

	// money out — tax and borrowing
	{"GST PAYMENT", Out, "Taxes Paid"},
	{"GST", Out, "Taxes Paid"},
	{"TDS", Out, "Taxes Paid"},
	{"INCOME TAX", Out, "Taxes Paid"},
	{"ADVANCE TAX", Out, "Taxes Paid"},
	{"PROFESSION TAX", Out, "Taxes Paid"},
	{"BIR", Out, "Taxes Paid"},
	{"PERCENTAGE TAX", Out, "Taxes Paid"},
	{"EMI", Out, "Loan Repayment"},
	{"LOAN REPAYMENT", Out, "Loan Repayment"},
	{"LOAN INSTALMENT", Out, "Loan Repayment"},

	// money out — not expenses at all
	{"ATM WDL", Out, "Cash Withdrawn"},
	{"ATM CASH", Out, "Cash Withdrawn"},
	{"CASH WITHDRAWAL", Out, "Cash Withdrawn"},
	{"CASH WDL", Out, "Cash Withdrawn"},
	{"SELF", Out, "Own Account Transfer"},
	{"OWN ACCOUNT", Out, "Own Account Transfer"},
	{"DRAWINGS", Out, "Drawings"},
}
