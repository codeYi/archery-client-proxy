package model

type SQLRisk struct {
	ID        string `json:"id"`
	Level     string `json:"level"`
	Statement int    `json:"statement"`
	Title     string `json:"title"`
	Detail    string `json:"detail"`
}

type SQLAudit struct {
	Valid          bool      `json:"valid"`
	Line           int       `json:"line,omitempty"`
	Column         int       `json:"column,omitempty"`
	Error          string    `json:"error,omitempty"`
	StatementCount int       `json:"statementCount"`
	DMLCount       int       `json:"dmlCount"`
	DDLCount       int       `json:"ddlCount"`
	SQLType        string    `json:"sqlType,omitempty"`
	Tables         []string  `json:"tables,omitempty"`
	Operations     []string  `json:"operations,omitempty"`
	HighRisk       bool      `json:"highRisk"`
	Risks          []SQLRisk `json:"risks,omitempty"`
}

type Change struct {
	Group     string `json:"group"`
	Instance  string `json:"instance"`
	Database  string `json:"database"`
	SQL       string `json:"sql"`
	Title     string `json:"title"`
	DemandURL string `json:"demandURL"`
	NoBackup  bool   `json:"noBackup,omitempty"`
}

// IDs 由服务端解析并在提交时重新核对，前端仅选择名称。
type ChangeReview struct {
	GroupID    uint64   `json:"-"`
	InstanceID uint64   `json:"-"`
	Flow       string   `json:"flow"`
	Warnings   int      `json:"warnings"`
	Errors     int      `json:"errors"`
	Affected   int64    `json:"affected"`
	Advice     string   `json:"advice"`
	Advices    []string `json:"advices,omitempty"`
	Audit      SQLAudit `json:"audit"`
}

// 待办列表使用审批编号，变更记录使用业务编号。二者不能混用。
type WorkItem struct {
	Key      string `json:"key"`
	Title    string `json:"title"`
	Group    string `json:"group"`
	Owner    string `json:"owner"`
	Created  string `json:"created"`
	Status   string `json:"status"`
	Stage    string `json:"stage"`
	SQLType  string `json:"sqlType,omitempty"`
	Instance string `json:"instance,omitempty"`
	Database string `json:"database,omitempty"`
	Backup   string `json:"backup,omitempty"`
}

type WorkPage struct {
	Total int        `json:"total"`
	Rows  []WorkItem `json:"rows"`
}

type WorkDetail struct {
	Item           WorkItem `json:"item"`
	ID             string   `json:"id"`
	Instance       string   `json:"instance"`
	Database       string   `json:"database"`
	SQL            string   `json:"sql"`
	SQLType        string   `json:"sqlType,omitempty"`
	Tables         string   `json:"tables"`
	Limit          int      `json:"limit"`
	Expires        string   `json:"expires"`
	Flow           string   `json:"flow"`
	LastOperation  string   `json:"lastOperation"`
	Backup         string   `json:"backup"`
	CanReview      bool     `json:"canReview"`
	CanExecute     bool     `json:"canExecute"`
	Audit          SQLAudit `json:"audit"`
	ConfirmedRisks []string `json:"confirmedRisks,omitempty"`
}

const WorkPageSize = 20
