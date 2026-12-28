package model

import "errors"

// SnapshotBytes 是所有标签共享的结果快照预算。适配层也在解码时检查单次响应。
const SnapshotBytes = 128 << 20

var (
	ErrExpired        = errors.New("会话已过期，请重新登录")
	ErrDenied         = errors.New("没有所需的查询权限")
	ErrResultTooLarge = errors.New("查询结果超过单批内存预算")
)

type Session struct {
	LoginWarning   string `json:"loginWarning,omitempty"`
	DisplayName    string `json:"displayName,omitempty"`
	WatermarkUser  string `json:"watermarkUser,omitempty"`
	User           string `json:"user"`
	NeedOTP        bool   `json:"needOTP"`
	SetupTOTP      bool   `json:"setupTOTP,omitempty"`
	CanTOTP        bool   `json:"canTOTP,omitempty"`
	CanSMS         bool   `json:"canSMS,omitempty"`
	Watermark      bool   `json:"watermark"`
	WatermarkError string `json:"watermarkError,omitempty"`
}
type Query struct {
	Instance string `json:"instance"`
	Database string `json:"database"`
	SQL      string `json:"sql"`
	Limit    int    `json:"limit"`
}
type Result struct {
	Columns  []string    `json:"columns"`
	Rows     [][]*string `json:"rows"`
	Duration string      `json:"duration"`
	Delay    string      `json:"delay"`
	Masked   bool        `json:"masked"`
	RuleHit  bool        `json:"ruleHit"`
}

// ApplicationGroups 同时给出手动可选范围和当前实例的候选组。
// 部分组未能核实时，候选列表不能作为唯一匹配的依据。
type ApplicationGroups struct {
	Groups     []string `json:"groups"`
	Matching   []string `json:"matching"`
	Incomplete bool     `json:"incomplete"`
}

// AccessSnapshot 仅含当前用户的有效查询授权。完整列表仍不代表全部角色权限。
type AccessSnapshot struct {
	Grants   []AccessGrant `json:"grants"`
	Complete bool          `json:"complete"`
}

// AccessGrant 中空表名表示库级权限，库名为 * 表示实例下所有库。
type AccessGrant struct {
	Instance string `json:"instance"`
	Database string `json:"database"`
	Table    string `json:"table"`
	Expires  string `json:"expires"`
	Limit    int    `json:"limit"`
}

type Application struct {
	Instance string `json:"instance"`
	Database string `json:"database"`
	Table    string `json:"table"`
	Group    string `json:"group"`
	Title    string `json:"title"`
	Expires  string `json:"expires"`
	Limit    int    `json:"limit"`
}

// ApplicationReceipt 只有在申请成功后才返回。无法唯一确定详情时保留列表入口。
type ApplicationReceipt struct {
	DetailURL string `json:"detailURL"`
	ListURL   string `json:"listURL"`
}

type Grant struct {
	ApplyID   string `json:"applyID,omitempty"`
	DetailURL string `json:"detailURL"`
	Owner     string `json:"owner"`
	Instance  string `json:"instance"`
	Database  string `json:"database"`
	Table     string `json:"table"`
	Group     string `json:"group"`
	Title     string `json:"title"`
	Expires   string `json:"expires"`
	Status    string `json:"status"`
	Limit     int    `json:"limit"`
}

type ApplicationProgress struct {
	Status        string `json:"status"`
	Flow          string `json:"flow"`
	LastOperation string `json:"lastOperation"`
}
