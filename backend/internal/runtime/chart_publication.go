// 本文件属于 runtime 展示出口，控制每轮命盘事件的公开和去重。
// 人物与资料绑定仍由 Manager 和资产层核实，本文件不判定领域解读。
package runtime

import (
	"context"
	"regexp"
	"strings"
	"sync"

	"github.com/observer-mimiron/suanming-agent/internal/intent"

	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

type chartToolKey struct{}
type chartOwnerKey struct{}

// withChartOwner 携带已核验的分题资产归属，不从当前焦点猜测多人的盘。
func withChartOwner(ctx context.Context, a state.DomainAsset) context.Context {
	return context.WithValue(ctx, chartOwnerKey{}, a)
}

var chartDisplayAction = regexp.MustCompile(`(?:(?:展示|显示|出示|给(?:我|他|她)?看|查看|看(?:一下|一眼|看)?).{0,6}(?:(?:八字|紫微|紫薇)?(?:命盘|盘面)|八字盘|紫微盘|紫薇盘)|(?:(?:八字|紫微|紫薇)?(?:命盘|盘面)|八字盘|紫微盘|紫薇盘).{0,6}(?:展示|显示|给(?:我|他|她)?看(?:看|一下)?|看一下))(?:吧|呢|呀|可以吗|好吗)?(?:[，,。！？!?；;\s]|$)`)

// 明确拒绝只绑定同一句中的盘面展示，避免“不要展开，展示命盘”被误判。
var chartDisplayRefusal = regexp.MustCompile(`(?:不(?:用|要|必|需要|想)|无需|别)[^，,。！？!?；;\n]{0,8}(?:展示|显示|出示|发|给(?:我|他|她)?看|看)[^，,。！？!?；;\n]{0,6}(?:(?:八字|紫微|紫薇)?(?:命盘|盘面)|八字盘|紫微盘|紫薇盘)|(?:不(?:用|要|必|需要|想)|无需|别)[^，,。！？!?；;\n]{0,8}(?:命盘|盘面)[^，,。！？!?；;\n]{0,6}(?:展示|显示|出示|发|给|看)|(?:命盘|盘面|八字盘|紫微盘|紫薇盘)[^，,。！？!?；;\n]{0,6}(?:不(?:用|要|必|需要|想)|无需|别)[^，,。！？!?；;\n]{0,6}(?:展示|显示|出示|发|给|看)|只(?:给|要|看|输出|回复)(?:文字|文本)`)

var chartCastingAction = regexp.MustCompile(`(?:(?:请|帮(?:我|他|她)?|给(?:我|他|她)?|重新|再)[^，,。！？!?；;\n]{0,8}|(?:八字|紫微|紫薇)|^)(?:排(?:个|一下)?盘|起(?:个|一)?盘)(?:吧|呢|呀)?(?:[，,。！？!?；;\s]|$)`)
var chartCastingRefusal = regexp.MustCompile(`(?:不(?:用|要|必|需要|想)|无需|别)[^，,。！？!?；;\n]{0,8}(?:排(?:个|一下)?盘|起(?:个|一)?盘)`)

// requestsChartDisplay 仅接受要求展示盘面的动作，不把普通“看事业”视为看盘。
func requestsChartDisplay(message string) bool {
	return (chartDisplayAction.MatchString(message) || (chartCastingAction.MatchString(message) && !chartCastingRefusal.MatchString(message))) && !chartDisplayRefusal.MatchString(message)
}

type chartPublicationSink struct {
	sink        EventSink
	st          *state.SessionState
	force       bool
	forceDomain string
	refuse      bool
	singleFact  bool
	allowSwitch bool
	mu          sync.Mutex
	seen        map[string]bool
	published   map[string]bool
	declined    map[string]bool
	accepted    map[string]bool
	subjects    map[string]bool
}

// newChartPublicationSink 在统一执行入口包装真实事件接收方，私有 worker 不使用它。
func newChartPublicationSink(sink EventSink, st *state.SessionState, route policy.ApprovedRoute, message string) *chartPublicationSink {
	if sink == nil || st == nil {
		return nil
	}
	people := map[string]bool{}
	for _, p := range route.AnswerParts {
		if p.Kind != "reading" {
			continue
		}
		for _, subject := range p.Subjects {
			people[subject] = true
		}
	}
	refuse := chartDisplayRefusal.MatchString(message)
	force := requestsChartDisplay(message)
	// 待补资料恢复原问题时，保留当时的展示要求；新一轮明确改口优先。
	if route.ResumePending && st.Pending != nil && !refuse && !force {
		refuse = chartDisplayRefusal.MatchString(st.Pending.Question)
		force = requestsChartDisplay(st.Pending.Question)
		message = st.Pending.Question
	}
	// 单字段查询仍需保存新盘供后续使用，但明确限定只答这一项时不附带整盘卡片。
	fact, _, _ := intent.MatchNatalFact(message, route.Slots.Profile)
	singleFact := fact != "" && strings.ContainsAny(message, "只仅") && !force
	match := chartDisplayAction.FindString(message)
	if match == "" {
		match = chartCastingAction.FindString(message)
	}
	forceDomain := ""
	if intent.MentionsBaziMethod(match) && !intent.MentionsZiweiMethod(match) {
		forceDomain = "bazi-chart"
	} else if intent.MentionsZiweiMethod(match) && !intent.MentionsBaziMethod(match) {
		forceDomain = "ziwei-chart"
	}
	return &chartPublicationSink{sink: sink, st: st, force: force, forceDomain: forceDomain, refuse: refuse, singleFact: singleFact, allowSwitch: len(people) <= 1, seen: map[string]bool{}, published: map[string]bool{}, declined: map[string]bool{}, accepted: map[string]bool{}, subjects: map[string]bool{}}
}

// Emit 仅在成功发送后记账；同轮同一归属只发一次，问事盘按 Case 区分。
func (s *chartPublicationSink) Emit(ctx context.Context, evt Event) error {
	data, ok := evt.Data.(map[string]any)
	if evt.Type != "component" || !ok {
		return s.sink.Emit(ctx, evt)
	}
	component, _ := data["type"].(string)
	if component != "bazi-chart" && component != "ziwei-chart" && component != "qimen-chart" {
		return s.sink.Emit(ctx, evt)
	}
	if s.singleFact && component != "qimen-chart" {
		return nil
	}
	// 流年工具只返回年度投影，不能冒充本命盘组件。
	if tool, _ := ctx.Value(chartToolKey{}).(string); tool == "ziwei_liunian" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	owner, subject := "", ""
	if a, ok := ctx.Value(chartOwnerKey{}).(state.DomainAsset); ok {
		owner = a.OwnerID
		if len(a.SubjectIDs) == 1 {
			subject = a.SubjectIDs[0]
		}
	} else if component == "qimen-chart" {
		owner = s.st.ActiveFocus.CaseID
	} else {
		owner = s.st.ActiveFocus.ProfileRevisionID
		if len(s.st.ActiveFocus.SubjectIDs) == 1 {
			subject = s.st.ActiveFocus.SubjectIDs[0]
		}
	}
	// 缺少归属时不可向公开出口推测盘属于谁。
	if owner == "" {
		return nil
	}
	if s.refuse {
		if component != "qimen-chart" {
			s.declined[owner] = true
		}
		return nil
	}
	// 指定查看某一领域时，不因换人或新盘而额外展示其他领域。
	if s.force && s.forceDomain != "" && s.forceDomain != component {
		return nil
	}
	key := component + ":" + owner
	if s.seen[key] {
		return nil
	}
	if component != "qimen-chart" {
		force := s.force && (s.forceDomain == "" || s.forceDomain == component)
		if s.st.DeclinedNatalCharts[owner] && !force {
			return nil
		}
		switchSubject := s.allowSwitch && subject != "" && s.st.LastPublishedChartSubject != "" && subject != s.st.LastPublishedChartSubject
		// 已公开同一资料的出生盘后，新加入的专家只提供解读；计算出另一领域的盘不代表用户要看盘。
		alreadyPublic := s.st.PublishedNatalCharts["bazi-chart:"+owner] || s.st.PublishedNatalCharts["ziwei-chart:"+owner]
		sentThisTurn := s.published["bazi-chart:"+owner] || s.published["ziwei-chart:"+owner]
		if !force && (sentThisTurn || alreadyPublic && !switchSubject) {
			if subject != "" {
				s.subjects[subject] = true
			}
			return nil
		}
	}
	if err := s.sink.Emit(ctx, evt); err != nil {
		return err
	}
	s.seen[key] = true
	if component != "qimen-chart" {
		s.published[key] = true
		if s.force {
			s.accepted[owner] = true
		}
		if subject != "" {
			s.subjects[subject] = true
		}
	}
	return nil
}

// commit 在执行收口后合并发送记录，避免分题快照覆盖它；失败发送不会写入。
func (s *chartPublicationSink) commit() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.published) == 0 && len(s.subjects) == 0 && len(s.declined) == 0 {
		return
	}
	if s.st.PublishedNatalCharts == nil {
		s.st.PublishedNatalCharts = map[string]bool{}
	}
	for key := range s.published {
		s.st.PublishedNatalCharts[key] = true
	}
	if len(s.declined) > 0 && s.st.DeclinedNatalCharts == nil {
		s.st.DeclinedNatalCharts = map[string]bool{}
	}
	for owner := range s.declined {
		s.st.DeclinedNatalCharts[owner] = true
	}
	for owner := range s.accepted {
		delete(s.st.DeclinedNatalCharts, owner)
	}
	if len(s.subjects) == 1 {
		for subject := range s.subjects {
			s.st.LastPublishedChartSubject = subject
		}
	} else if len(s.subjects) > 1 {
		s.st.LastPublishedChartSubject = ""
	}
}
