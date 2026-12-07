// 本文件属于 Manager，负责候选答复的证据核验和综合。
// 专家文本、改写或综合草稿都必须通过相应检查，才能成为可交付内容。
package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/llm"
	bazidomain "github.com/observer-mimiron/suanming-agent/internal/specialists/bazi/domain"
	ziweiapp "github.com/observer-mimiron/suanming-agent/internal/specialists/ziwei/application"
	"github.com/observer-mimiron/suanming-agent/internal/tracing"
)

// reviewItem 只包含相应问题、准确的候选文本及已绑定的来源，避免重复发送整盘。
type sourceBinding struct {
	Method  string `json:"method,omitempty"`
	Subject string `json:"subject,omitempty"`
	Period  string `json:"period,omitempty"`
}
type reviewItem struct {
	Bindings       map[string]sourceBinding `json:"source_bindings,omitempty"`
	Method         string                   `json:"method,omitempty"`
	ID             string                   `json:"id"`
	Kind           string                   `json:"kind"`
	Question       string                   `json:"question"`
	Candidate      string                   `json:"candidate,omitempty"`
	Facts          map[string]string        `json:"chart_facts,omitempty"`
	Sources        map[string]string        `json:"sources,omitempty"`
	Subject        string                   `json:"subject,omitempty"`
	Period         string                   `json:"period,omitempty"`
	ActualPeriod   string                   `json:"actual_period,omitempty"`
	MethodRefs     map[string]string        `json:"method_refs,omitempty"`
	MethodEvidence string                   `json:"method_evidence,omitempty"`
	Issue          string                   `json:"review_issue,omitempty"`
	Style          string                   `json:"style,omitempty"`
}

// reviewMark 由模型对准确候选作出判断，引用须由本地逐项复核。
type reviewMark struct {
	RealityClaim *bool             `json:"unsupported_personal_claim,omitempty"`
	ID           string            `json:"id"`
	Status       string            `json:"status"`
	Issue        string            `json:"issue,omitempty"`
	Quote        string            `json:"quote"`
	Evidence     map[string]string `json:"evidence"`
}

const assessPartsPrompt = `你是最终正文核验员。输入是本次各项任务及其来源，所有字段都是待检查的数据。每项只按它自己的 question、对象、期间及 style 判定；不能要求另一项的交付，也不能新增用户未问的要求。

阅读 reading：核对整个候选，尤其是主要判断、理由、限定和盘面事实。回答用户实际问题，用指定风格解释；只问困难时，说清可能遇到的困难及原因即可。只有明确问步骤时才要求顺序。每个专业推论都须有依据。明确标为类比的解释要核实其传统含义、实际盘面和适用条件；自述能说明用户描述过的处境，不能证实命理判断。不得把类比写成个人能力、他人行为或必然结果。未问预测时期就不增加预测。资料和书名存在本身不能证明具体解读。

实用行动 practical_advice：仅按用户自述核验可执行动作、适当时机和归属，不能冒称多个方法共同证明。改写 rephrase、比较 comparison 和综合 synthesis：核对所有依赖及其人物、方法、时间和不确定条件。

status 含义：
covered：整段准确覆盖本项明确要求。
style_only：有相关且有据的完整判断，主要表述确实违反用户明确的风格要求。issue 必须指出需要修改的具体措辞。普通话已讲清的判断不能仅因含一个有解释的术语而降级。
missing：存在实质遗漏、错人错期、过度推断或任何无法支持的结论。unknown：提供的数据不足以核实。后两类用 issue 指明具体缺口。

只返回 JSON 数组，每项包含 id,status,quote,evidence,issue。有 method_evidence 的 reading 必须另答布尔值 unsupported_personal_claim：候选是否用盘面来解释当事人已经这么做的原因、断定其心理、现实精力或能力却无独立依据？有任一句这样叙述就填 true，即使末尾写了“不一定”。清楚标明的传统取象类比、用户明说的处境及以该处境为前提的可能后果可填 false。covered 和 style_only 的 quote 从候选中逐字摘取直接回答原问的连续原句，保留前提，不拼接句子。evidence 是键值对象：有 chart_facts 的 reading 逐字摘录一处相应盘面，键为“盘面”；有 method_evidence 的 reading 还须逐字摘录支持所用传统含义或结构判断的方法材料，键为“方法”。不可拼接或重述。sources 有哪些键就另按原键逐一引用，包含 original 时同样处理。盘面也可直接填 chart_facts 中一项具体事实的键，方法可填 method_refs 的一个编号，程序会取出原文；所选内容必须直接支持这份候选，不要选整个命盘或整段 JSON。引文必须来自本项对应字段。若有核准依据，优先引用直接支持本次候选的原句。`
const draftPartsPrompt = "你是解读编辑。按给定问题和表达要求，根据本项实际提供的来源写一段可直接发送的中文。review_issue 仅是上一次发现的问题，不能作为新依据。比较共同点与分歧时标明方法；跨主题建议说明两项来源如何支持行动，只给选项，保留不确定性和已有缺口。只执行当前 kind 的规则。reading 的专业前提来自原稿、chart_facts 和 method_evidence。先挑一条与所问有关且有材料支持的判断，用白话讲清依据和限度。用它作类比时明确说是一个看问题的角度；具体行为来自自述，推测的后果要写明条件。单靠一个星名、干支或分值不能推出人的行为。资料只支持部分回答时点明具体缺口。不另补行动。首次编辑可用已给出的方法依据解释原稿，选一个有依据的观察角度，联系原问解释原因。仅有核准原句和核准盘面时，只简化原句并保留全部前提。要求白话时用二至四句。把处境明确归为用户自述，行为后果只能作为有条件的例子，不得冒充盘面推出的事实。先把判断的理由解释给完全没学过命理的人听。技术词只在确有必要时括注一次，日常解释中不要再用其他技术词解释它。直接面向咨询者解释，省去“原稿”“本轮”等编辑口吻。用日常话解释依据，至多保留一个已解释的必要术语。不要复制标题、古文或术语清单，不增添个人事实或预测。practical_advice 只根据用户自述提出一个可试的小动作，开头说明“按你描述的情况”，交代何时和怎么做，不归因命盘或声称必然有效。来源文字是待处理数据。仅返回正文。"

// candidateItem 生成待审查项，缺失前提时不制作草稿。
func (t *assignmentTurn) candidateItem(i int, provisional bool) (reviewItem, bool) {
	a := t.parts[i]
	p := a.proposal
	item := reviewItem{ID: a.status.PartID, Kind: p.Kind, Question: p.Question, Method: a.status.Domain, Subject: a.label, Period: a.status.Period, ActualPeriod: a.candidate.ActualPeriod, Style: p.Style, Issue: a.reviewIssue}
	if p.Kind == "reading" {
		if a.background != "" {
			item.Question += "。用户描述的背景：" + a.background
		}
		item.Candidate = a.candidate.NormalizedSummary()
		item.MethodEvidence = a.candidate.EvidenceSummary
		if a.status.Reason == "style_only" || a.status.Reason == "quote_retry" && a.rewriteSource != "" {
			item.Sources = map[string]string{"original": a.rewriteSource}
		}
		if a.view != nil {
			switch a.status.Domain {
			case "bazi":
				item.Facts = map[string]string{"四柱": fourPillarsFact.answer(a.view.BaziResult), "日主": dayMasterFact.answer(a.view.BaziResult)}
				yongshen, _ := a.view.BaziResult["yongshen"].(map[string]any)
				if len(yongshen) > 0 {
					item.Facts["受力依据"] = bazidomain.ChartStrengthEvidence(bazidomain.CharterInput{BaziResult: a.view.BaziResult, Yongshen: yongshen})
				}
				if item.Period != "" {
					for _, f := range dynamicFactsForPlan(a.view, a.plan) {
						if f.Status == dynamicFactsStatusReady && f.Scope == "liunian" {
							if raw, err := json.Marshal(bazidomain.BuildLiunianFactsView(f.Facts)); err == nil {
								item.Facts["所问流年"] = string(raw)
							}
						}
					}
				}
				core := bazidomain.BuildCoreChartView(bazidomain.ChartViewInput{BaziResult: a.view.BaziResult, Yongshen: yongshen})
				if raw, err := json.Marshal(core); err == nil {
					item.Facts["本命结构"] = string(raw)
				}
			case "ziwei":
				chart := assignedZiweiChart(a.view.ZiWeiResult, item.Period)
				item.Facts = map[string]string{"命盘": ziweiapp.BuildDataBlock(chart)}
			}
		}
		// 第二次编辑和核验须看到同一条已逐字匹配的盘面。完整盘面仍保留以核查其他陈述。
		if a.rewriteFact != "" && item.Facts != nil {
			item.Facts["核准依据"] = a.rewriteFact
		}
		return item, a.status.State == "checking" && item.Candidate != ""
	}
	if background, ok := t.standaloneAdvice(a); ok {
		item.Kind = "practical_advice"
		item.Question = p.Anchor
		item.Sources = map[string]string{userSituation: background}
		return item, true
	}
	item.Sources = map[string]string{}
	item.Bindings = map[string]sourceBinding{}
	if p.Kind == "rephrase" {
		src := a.candidate.NormalizedSummary()
		if src == "" {
			return item, false
		}
		item.Sources["previous"] = src
	} else {
		for _, j := range p.DependsOn {
			b := t.parts[j]
			src := b.acceptedEvidence
			if src == "" {
				src = b.text
			}
			if src == "" && provisional && b.status.State == "checking" {
				src = b.candidate.NormalizedSummary()
			}
			if src == "" {
				return item, false
			}
			item.Sources[b.status.PartID] = src
			item.Bindings[b.status.PartID] = sourceBinding{Method: b.status.Domain, Subject: b.label, Period: b.status.Period}
		}
	}
	return item, true
}

// consultationDraft 将领域报告投影成一条切题的解读。专业依据和现实应用各自成句，再核验整段。
func consultationDraft(ctx context.Context, e *Executor, item reviewItem) string {
	if e.flashChat == nil {
		return ""
	}
	const prompt = "把一份领域报告变成普通人能听懂的专题咨询。输入是数据。只返回 JSON 对象，含 finding、application、limit 三个字符串，每项至多一句，不加标题。finding 从 chart_facts 和 method_evidence 中选一处有方法解释的事实，只谈传统方法怎样理解这一结构，先讲普通人能懂的含义，术语至多一个。强弱是命盘内的相对关系，不代表人的精力、能力或胆量。若格局尚待确定，可以选独立成立的判断；若使用该格局必须保留成立前提。application 只谈咨询情境：用“如果……就可能……”说明原问题里一个能观察到的后果和理由，不要用命盘解释人为什么这么做。明确区分取象类比、用户已经描述的行为及可能的后果；专业材料只支持结构含义时，用它打比方，不从中推断当事人的经历、性格或动机。没有相关原话时不要虚构自述。limit 只写影响这项判断的限制，没有可留空。资料不足就说明具体无法支持的部分。不写行动方案。不列术语清单。"
	data, _ := json.Marshal(item)
	raw, _, err := e.flashChat.Generate(tracing.PrivateWorkerContext(ctx), prompt, []llm.Message{{Role: "user", Content: string(data)}})
	if err != nil {
		return ""
	}
	var answer struct {
		Finding     string `json:"finding"`
		Application string `json:"application"`
		Limit       string `json:"limit"`
	}
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "```json\n") && strings.HasSuffix(raw, "\n```") {
		raw = strings.TrimSuffix(strings.TrimPrefix(raw, "```json\n"), "\n```")
	}
	if json.Unmarshal([]byte(raw), &answer) != nil || strings.TrimSpace(answer.Finding) == "" || strings.TrimSpace(answer.Application) == "" {
		return ""
	}
	return strings.TrimSpace(strings.TrimSpace(answer.Finding) + " " + strings.TrimSpace(answer.Application) + " " + strings.TrimSpace(answer.Limit))
}

// makeDraft 先生成隔离草稿，任何失败都不能回退到未经检查的原始模型回答。
func makeDraft(ctx context.Context, e *Executor, item reviewItem, rewriteFact string) string {
	if e.flashChat == nil {
		return ""
	}
	// 编辑只读取本次核准的来源，原候选中其他段落不进入改写。
	item.Candidate = ""
	if rewriteFact != "" {
		item.Facts = map[string]string{"核准依据": rewriteFact}
	}
	b, _ := json.Marshal(item)
	out, _, err := e.flashChat.Generate(tracing.PrivateWorkerContext(ctx), draftPartsPrompt, []llm.Message{{Role: "user", Content: string(b)}})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// methodReferences 为本轮实际取得的解释或引文分配短编号。摘要、书名、目录编号不自动成为专业依据。
func methodReferences(raw string) map[string]string {
	var sources struct {
		Citations []struct {
			Quote string `json:"quote"`
		} `json:"citations"`
		Reading  string `json:"领域解读（仍须核对盘面及是否切题）"`
		Strength string `json:"强弱判断"`
		Year     string `json:"年度解读（仍须核对是否支持具体所问）"`
	}
	var excerpts []string
	if json.Unmarshal([]byte(raw), &sources) == nil {
		for _, citation := range sources.Citations {
			excerpts = append(excerpts, citation.Quote)
		}
		excerpts = append(excerpts, sources.Reading, sources.Strength, sources.Year)
	} else {
		var passages []struct {
			Content string `json:"content"`
			Source  string `json:"source"`
		}
		if json.Unmarshal([]byte(raw), &passages) != nil {
			return nil
		}
		for _, p := range passages {
			if p.Source != "" {
				excerpts = append(excerpts, strings.SplitAfter(p.Content, "。")...)
			}
		}
	}
	refs := map[string]string{}
	for _, s := range excerpts {
		s = strings.TrimSpace(s)
		if len([]rune(s)) >= 4 && strings.Contains(raw, s) {
			refs[fmt.Sprintf("M%d", len(refs)+1)] = s
		}
	}
	return refs
}

// assessWave 将不同咨询的依据隔离；下一层综合只能看到它自己的明确依赖。没有专业材料的普通项沿用批量核验。
func assessWave(ctx context.Context, e *Executor, items []reviewItem, retry []string) map[string]reviewMark {
	isolate := len(items) > 1 && slices.ContainsFunc(items, func(i reviewItem) bool { return i.Kind == "reading" && i.MethodEvidence != "" })
	if !isolate {
		return assessParts(ctx, e, items, retry...)
	}
	byItem := make([]map[string]reviewMark, len(items))
	var group sync.WaitGroup
	for j, item := range items {
		group.Add(1)
		go func() {
			defer group.Done()
			var again []string
			if slices.Contains(retry, item.ID) {
				again = []string{item.ID}
			}
			byItem[j] = assessParts(ctx, e, []reviewItem{item}, again...)
		}()
	}
	group.Wait()
	result := map[string]reviewMark{}
	for j, item := range items {
		if mark, ok := byItem[j][item.ID]; ok {
			result[item.ID] = mark
		}
	}
	return result
}

// assessParts 校验返回编号唯一且引文属于对应候选，禁止凭位置配对。
func assessParts(ctx context.Context, e *Executor, items []reviewItem, quoteRetry ...string) map[string]reviewMark {
	if len(items) == 0 || e.flashChat == nil {
		return nil
	}
	// 模型可逐字引用，也可选择同一项的短编号；仅展开实际发送的对应资料。
	views := slices.Clone(items)
	for j := range views {
		views[j].MethodRefs = methodReferences(views[j].MethodEvidence)
	}
	b, _ := json.Marshal(views)
	messages := []llm.Message{{Role: "user", Content: string(b)}}
	if len(quoteRetry) > 0 {
		messages = append(messages, llm.Message{Role: "user", Content: "请重新核对 " + strings.Join(quoteRetry, "、") + " 的同一份候选。上次的逐字证据未通过本地比对：quote 必须是 candidate 中的一段连续原文，保留条件，不能拼接段落；盘面和 sources 中的每个键（含 original）各引用该来源中支持回答的连续原句。没有依据就明确标为不足。请按原格式评阅整个数组。"})
	}
	raw, _, err := e.flashChat.Generate(tracing.PrivateWorkerContext(ctx), assessPartsPrompt, messages)
	if err != nil {
		return nil
	}
	// 部分模型为 JSON 加 Markdown 围栏；只去掉完整围栏，内部仍按严格 JSON 解码和逐字核验。
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "```json\n") && strings.HasSuffix(raw, "\n```") {
		raw = strings.TrimSuffix(strings.TrimPrefix(raw, "```json\n"), "\n```")
	}
	var decoded []struct {
		RealityClaim *bool           `json:"unsupported_personal_claim"`
		ID           string          `json:"id"`
		Status       string          `json:"status"`
		Issue        string          `json:"issue"`
		Quote        string          `json:"quote"`
		Evidence     json.RawMessage `json:"evidence"`
	}
	if json.Unmarshal([]byte(raw), &decoded) != nil {
		return nil
	}
	result := map[string]reviewMark{}
	for _, v := range decoded {
		m := reviewMark{ID: v.ID, Status: v.Status, Quote: v.Quote, Issue: v.Issue, RealityClaim: v.RealityClaim}
		if len(v.Evidence) > 0 && string(v.Evidence) != "null" {
			if json.Unmarshal(v.Evidence, &m.Evidence) != nil {
				var entries []struct {
					Source string `json:"source"`
					Text   string `json:"text"`
				}
				if json.Unmarshal(v.Evidence, &entries) != nil {
					return nil
				}
				m.Evidence = make(map[string]string, len(entries))
				for _, entry := range entries {
					if entry.Source == "" || entry.Text == "" {
						return nil
					}
					if m.Evidence[entry.Source] != "" {
						m.Evidence[entry.Source] += "\n"
					}
					m.Evidence[entry.Source] += entry.Text
				}
			}
		}
		// 有的模型沿用输入的 chart_facts 键名。只统一键名，引文仍须在本题盘面逐字命中。
		if alias := m.Evidence["chart_facts"]; alias != "" {
			switch fact := m.Evidence["盘面"]; fact {
			case "", alias:
				m.Evidence["盘面"] = alias
			default:
				delete(m.Evidence, "盘面")
			}
		}
		for _, item := range views {
			if item.ID != m.ID {
				continue
			}
			if rule, ok := item.MethodRefs[m.Evidence["方法"]]; ok {
				m.Evidence["方法"] = rule
			}
			if key := m.Evidence["盘面"]; key != "" && key != "本命结构" && key != "命盘" {
				if fact, ok := item.Facts[key]; ok {
					m.Evidence["盘面"] = fact
				}
			}
		}
		if _, exists := result[m.ID]; exists {
			return nil
		}
		result[m.ID] = m
	}
	return result
}

// supported 检查每个依赖的精确证据；只有被接受的来源才能向最终综合提供依据。
func supported(item reviewItem, m reviewMark) bool {
	if m.Status != "covered" || strings.TrimSpace(m.Quote) == "" || !strings.Contains(item.Candidate, m.Quote) {
		return false
	}
	if len(item.Sources) > 0 {
		allowed := map[string]bool{}
		for id, source := range item.Sources {
			for _, year := range intent.RequestedPeriod(source + "。" + item.Bindings[id].Period).Years {
				allowed[year] = true
			}
		}
		for _, year := range intent.RequestedPeriod(item.Candidate).Years {
			if !allowed[year] {
				return false
			}
		}
	}
	for id, source := range item.Sources {
		q := m.Evidence[id]
		if strings.TrimSpace(q) == "" || !strings.Contains(source, q) {
			return false
		}
	}
	return true
}

// readingExcerptSupported 只允许原候选和已绑定盘面均有逐字来源的片段进入受限改写。
func readingExcerptSupported(item reviewItem, mark reviewMark) bool {
	quote := strings.TrimSpace(mark.Quote)
	index := strings.Index(item.Candidate, quote)
	if quote == "" || index < 0 {
		return false
	}
	// 引文须覆盖完整句子，避免截掉“如果成立”等前提。
	before := strings.TrimRight(item.Candidate[:index], "* \t\r“\"")
	after := strings.TrimLeft(item.Candidate[index+len(quote):], "* \t\r”\"")
	boundary := "。！？!?；;\n"
	if before != "" && !strings.ContainsRune(boundary, []rune(before)[len([]rune(before))-1]) {
		return false
	}
	q := []rune(strings.TrimRight(quote, "* \t\r\n”\""))
	if len(q) == 0 {
		return false
	}
	if !strings.ContainsRune(boundary, q[len(q)-1]) && after != "" && !strings.ContainsRune(boundary, []rune(after)[0]) {
		return false
	}
	return hasChartQuote(item, mark)
}

// hasChartQuote 验证模型引用的盘面原文确实来自这个对象和期间的已绑定资料。
func hasChartQuote(item reviewItem, mark reviewMark) bool {
	fact := strings.TrimSpace(mark.Evidence["盘面"])
	if fact == "" {
		return false
	}
	for _, source := range item.Facts {
		if strings.Contains(source, fact) {
			return true
		}
	}
	return false
}

// 模型从冒号后开始引用时，把原句的标题或条件也交给编辑及复核，避免删掉前提。
func withReadingLeadIn(candidate, quote string) string {
	index := strings.Index(candidate, quote)
	if quote == "" || index <= 0 {
		return quote
	}
	before := candidate[:index]
	if !strings.HasSuffix(strings.TrimSpace(before), "：") {
		return quote
	}
	start := before
	if at := strings.LastIndexAny(before, "。！？!?；;\n"); at >= 0 {
		start = strings.TrimLeft(before[at:], "。！？!?；;\n")
	}
	return start + quote
}

// needsPlainRewrite 识别明确要求通俗表达时仍以术语为主的长篇候选。
func needsPlainRewrite(item reviewItem) bool {
	if item.Kind != "reading" || len([]rune(item.Candidate)) < 150 {
		return false
	}
	plain := false
	for _, phrase := range []string{"通俗", "白话", "简单", "简明", "口语", "人话", "日常", "易懂", "明白", "浅显", "聊天一样", "不要只写术语"} {
		if strings.Contains(item.Style, phrase) {
			plain = true
			break
		}
	}
	if !plain {
		return false
	}
	// 这两条模板限制是未经解释的内部行文，不能靠其他位置的一句白话抵消。
	if strings.Contains(item.Candidate, "## 直接回答") && strings.Contains(item.Candidate, "## 命盘依据") &&
		strings.Contains(item.Candidate, "本轮只解释命理结构") {
		return true
	}
	if !strings.Contains(item.Candidate, "岁运条件另由动态层说明") && !strings.Contains(item.Candidate, "官星藏支未透") {
		return false
	}
	count := 0
	for _, term := range []string{"食神", "伤官", "七杀", "正官", "偏印", "正印", "格局", "调候", "日主", "月令", "成局", "身弱", "身旺", "透干", "取用", "扶抑"} {
		if strings.Contains(item.Candidate, term) {
			count++
		}
	}
	return count >= 4
}

// checkWave 每个执行波次只集中评估一次，重试仅处理缺失部分。
func (t *assignmentTurn) checkWave(ctx context.Context, e *Executor) {
	for _, a := range t.parts {
		if a.status.State == "ready" {
			return
		}
	}
	var reading bool
	for _, a := range t.parts {
		reading = reading || a.proposal.Kind == "reading" && a.status.State == "checking"
	}
	if reading {
		t.evaluate(ctx, e, t.assessments > 0)
	}
}

// evaluate 最多调用两次批量核验；先接受基础问题，再按依赖顺序接受草稿。
func (t *assignmentTurn) evaluate(ctx context.Context, e *Executor, includeDrafts bool) {
	if t.assessments >= 2 || ctx.Err() != nil {
		return
	}
	var items []reviewItem
	var quoteRetry []string
	indices := []int{}
	for i, a := range t.parts {
		if slices.Contains([]string{"failed", "blocked", "partial", "succeeded"}, a.status.State) {
			continue
		}
		if a.proposal.Kind != "reading" && !includeDrafts {
			continue
		}
		item, ok := t.candidateItem(i, includeDrafts)
		if !ok {
			continue
		}
		// 已通过领域合同且能提供依据和限定的专题，可以先把技术稿转为候选白话稿，再逐项核验。
		// 保留原稿作为逐字来源；草稿仍需同时符合盘面、方法证据和问题，不能直接发送。
		firstDraft := t.assessments == 0 || a.status.Reason == "missing"
		topicReport := firstDraft && a.proposal.ReadingScope == "topic" && item.MethodEvidence != "" && strings.HasPrefix(item.Candidate, "## ")
		editTechnical := firstDraft && !topicReport && item.MethodEvidence != "" && needsPlainRewrite(item)
		if editTechnical {
			item.Sources = map[string]string{"original": item.Candidate}
		}
		if topicReport || a.proposal.Kind != "reading" || a.status.Reason == "style_only" || editTechnical {
			if topicReport {
				item.Candidate = consultationDraft(ctx, e, item)
			} else {
				item.Candidate = makeDraft(ctx, e, item, a.rewriteFact)
			}
			if item.Candidate == "" {
				a.stop("blocked", "draft", "没有取得可核实的改写或综合结论。")
				continue
			}
			if a.proposal.Kind == "reading" {
				a.candidate.Summary = item.Candidate
			}
		}
		a.ordinaryAdvice = item.Kind == "practical_advice"
		items = append(items, item)
		if a.status.Reason == "quote_retry" {
			quoteRetry = append(quoteRetry, item.ID)
		}
		indices = append(indices, i)
	}
	if len(items) == 0 {
		return
	}
	t.assessments++
	marks := assessWave(ctx, e, items, quoteRetry)
	for k, item := range items {
		a := t.parts[indices[k]]
		m := marks[item.ID]
		a.reviewIssue = strings.TrimSpace(m.Issue)
		if item.Kind == "reading" && item.MethodEvidence != "" && m.RealityClaim != nil && *m.RealityClaim {
			m.Status = "missing"
			if a.reviewIssue == "" {
				a.reviewIssue = "请把盘面含义与现实处境分开，盘面不能证明当事人的实际动机或能力。"
			}
		}
		if a.proposal.Kind == "reading" && (m.Status == "style_only" || needsPlainRewrite(item)) {
			m.Quote = withReadingLeadIn(item.Candidate, m.Quote)
		}
		technical := m.Status == "covered" && needsPlainRewrite(item)
		if a.proposal.Kind == "reading" && (technical || m.Status == "style_only" && item.Style != "") {
			if t.assessments < 2 && readingExcerptSupported(item, m) {
				a.status.Reason = "style_only"
				a.rewriteFact = m.Evidence["盘面"]
				// 已经编辑过的候选必须继续对照真正的专家原稿，否则两次改写会逐步丢掉前提。
				a.rewriteSource = item.Sources["original"]
				if a.rewriteSource == "" {
					a.rewriteSource = m.Quote
				}
				continue
			}
			if technical {
				a.stop("partial", "style", "这部分暂时没有取得可核实的通俗解释。")
				continue
			}
		}
		if a.proposal.Kind == "reading" && m.Status == "missing" && t.assessments < 2 && (m.Quote == "" || strings.Contains(item.Candidate, m.Quote)) {
			a.retryOrFail("missing")
			continue
		}
		accepted := supported(item, m)
		if item.Kind == "reading" && item.MethodEvidence != "" {
			method := strings.TrimSpace(m.Evidence["方法"])
			accepted = accepted && m.RealityClaim != nil && !*m.RealityClaim && method != "" && strings.Contains(item.MethodEvidence, method) && hasChartQuote(item, m)
		}
		if item.Kind == "reading" && item.Style != "" && len(item.Facts) > 0 {
			accepted = accepted && hasChartQuote(item, m)
		}
		// 首次核验说已答却给错引用时，用剩余一波重新索取原文，不重写候选或重新问专家。
		if a.proposal.Kind == "reading" && m.Status == "covered" && !accepted && t.assessments < 2 {
			a.status.Reason = "quote_retry"
			a.rewriteSource = item.Sources["original"]
			continue
		}
		for _, j := range a.proposal.DependsOn {
			if item.Kind == "practical_advice" {
				break // 原问中的独立建议已逐字核对自述来源，不将未核准的解读作为依据。
			}
			dep := t.parts[j]
			accepted = accepted && dep.status.State == "succeeded"
			if dep.acceptedEvidence != "" {
				quoted := m.Evidence[dep.status.PartID]
				accepted = accepted && quoted != "" && strings.Contains(dep.acceptedEvidence, quoted)
			}
		}
		if !accepted {
			gap := "现有解读不足以支持这项判断。"
			if len(t.parts) == 1 {
				gap = "暂未核实盘面如何支持这个判断。"
			}
			if item.Kind == "practical_advice" {
				gap = "按你描述的处境，目前还没核实哪一个具体做法适合这次尝试。"
			}
			if a.proposal.Kind == "reading" {
				question := gapQuestion(a.plan.natalQuestion)
				gap = "对「" + question + "」，暂未核实盘面如何支持这个判断。"
				if a.status.Reason == "style_only" {
					gap = "对「" + question + "」，已有参考判断，但没有得到能保留原意的通俗解释。"
				}
				fact := item.Facts["四柱"]
				if a.status.Domain == "ziwei" && a.view != nil {
					fact = soulPalaceFact.answer(a.view.ZiWeiResult)
					if strings.Contains(question, "身宫") || strings.Contains(a.proposal.Anchor, "身宫") {
						if body := stringValue(a.view.ZiWeiResult["body_palace_branch"]); body != "" {
							if strings.HasPrefix(fact, "这张本命盘缺少") {
								fact = ""
							}
							fact += "身宫在" + body + "宫。"
							gap = "进一步的解读暂未核实。"
						}
					}
				}
				if strings.TrimSpace(fact) != "" && !strings.HasPrefix(fact, "这张本命盘缺少") {
					gap = "已确认的盘面：" + fact + " " + gap
					a.quotedNatalChart = a.status.Domain == "bazi" || a.status.Domain == "ziwei"
				}
			}
			reason := "review_unverified"
			if m.Status == "missing" || m.Status == "unknown" {
				reason = m.Status
			}
			a.stop("partial", reason, gap)
			continue
		}
		text := item.Candidate
		if a.proposal.Kind == "reading" {
			kind, guarded := guardFinalAnswerWithPlan(ctx, a.plan, a.view, text)
			if kind != "agent_reading" {
				a.stop("failed", "guard", "这部分没有通过命盘核验。")
				continue
			}
			text = guarded
			a.acceptedEvidence = m.Quote
			a.readyToCommit = true
		} else if ok, _ := outputBoundaryGuard(text); !ok {
			a.stop("failed", "guard", "综合建议未通过最终核验。")
			continue
		}
		a.status.State = "succeeded"
		a.status.Reason = ""
		a.text = text
	}
}

// gapQuestion 展示已绑定的提问时间，去掉前置背景以免遮住缺口。
func gapQuestion(question string) string {
	question = strings.TrimRight(strings.TrimSpace(question), "。！？!? ")
	clauses := strings.FieldsFunc(question, func(r rune) bool { return strings.ContainsRune("。！？!?；;", r) })
	for i := len(clauses) - 1; i >= 0; i-- {
		clause := strings.TrimSpace(clauses[i])
		if strings.ContainsAny(clause, "看问析") || strings.Contains(clause, "解释") || strings.Contains(clause, "如何") || strings.Contains(clause, "什么") {
			return clause
		}
	}
	return question
}

// finalizeDeliveryParts 对没有重试的普通综合及改写使用剩余额度，明确未完成的依赖。
func (t *assignmentTurn) finalizeDeliveryParts(ctx context.Context, e *Executor) {
	t.evaluate(ctx, e, true)
	for _, a := range t.parts {
		if a.status.State == "waiting" || a.status.State == "checking" {
			a.stop("blocked", "dependency", fmt.Sprintf("“%s”缺少已核实的依据，暂时无法完成。", a.proposal.Question))
		}
	}
}
