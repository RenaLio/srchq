// Package usage 定义各 provider 额度/余额查询的统一快照结构与接口。
// 各厂商把上游的计费口径（次数/credits/金额）翻译成 Snapshot，
// cmd 层只负责渲染。
package usage

import "context"

type Segment struct {
	Name  string   `json:"name"`
	Used  *float64 `json:"used,omitempty"`
	Total *float64 `json:"total,omitempty"`
	// Balance 是纯余额段（deepseek 式：无 used/total 概念时的余额值）。
	Balance *float64 `json:"balance,omitempty"`
}

// Snapshot 是一个 provider 的额度/余额统一视图。
// 指针字段为 nil 表示"上游没有这个概念"，而不是 0：
//   - Total == nil：无上限或纯预充值余额（此时展示 used / remaining）
//   - Used == nil：上游只提供余额（deepseek 式）
//   - Remaining == nil：上游只提供已用量
type Snapshot struct {
	Provider  string    `json:"provider"`
	PlanName  string    `json:"plan_name,omitempty"`
	Unit      string    `json:"unit,omitempty"` // requests | credits | USD | CNY
	Used      *float64  `json:"used,omitempty"`
	Total     *float64  `json:"total,omitempty"`
	Remaining *float64  `json:"remaining,omitempty"`
	Segments  []Segment `json:"segments,omitempty"`
	// Note 是无数字时的人类可读说明（如 keyless 通道无额度可查）。
	Note string `json:"note,omitempty"`
}

// Provider 由实现了额度查询的厂商包提供；
// 未实现的厂商在 cmd 层以 unsupported 原因标注。
type Provider interface {
	UsageName() string
	UsageSnapshot(ctx context.Context) (Snapshot, error)
}
