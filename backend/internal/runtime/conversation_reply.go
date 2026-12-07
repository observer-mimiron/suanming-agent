// 本文件属于 Manager 的普通对话入口，负责寒暄、能力介绍和无须个人资料的知识解释。
// 本轮不解析命盘对象或改写已绑定的咨询资产；下次个人咨询仍由原有执行计划处理。
package runtime

import (
	"context"
	"fmt"
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/mcp"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	baziapp "github.com/observer-mimiron/suanming-agent/internal/specialists/bazi/application"
	ziweiapp "github.com/observer-mimiron/suanming-agent/internal/specialists/ziwei/application"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/tools"
	"github.com/observer-mimiron/suanming-agent/internal/tracing"
)

// answerConversation 回应用户此刻的非排盘请求，仅将本轮实际路由投影给客户端。
func (e *Executor) answerConversation(ctx context.Context, sink EventSink, st *state.SessionState, route policy.ApprovedRoute, message string) (string, string, error) {
	kind := route.ConversationIntent
	priorWasConversation := policy.IsConversationOnly(st.Routing.ConversationIntent)
	st.Routing = state.RoutingSnapshot{ConversationIntent: kind, TaskIntent: route.TaskIntent, Confidence: route.Confidence}
	tracing.SetTraceAttributes(ctx, map[string]any{"conversation_intent": kind, "task_intent": route.TaskIntent, "decision_source": "supervisor"})
	var passages []mcp.Passage
	wantsQuote := containsAnyText([]string{message}, []string{"原文", "原句", "出处", "哪一章"})
	needsSource := kind == "explain_concept" && (wantsQuote || mcp.MentionsClassic(message))
	if needsSource {
		result := e.toolRunner.Run(ctx, tools.ToolRunRequest{ToolName: "knowledge_search", Approved: true, DecisionSource: kind, Params: map[string]any{"query": message, "top_k": float64(3)}})
		payload, _ := result.Data.(map[string]any)
		passages, _ = payload["passages"].([]mcp.Passage)
	}
	var answer string
	switch {
	case kind == "meta_help":
		answer = "可以直接聊近况或问术语。如果想看个人长期走势，可以用八字；想看命宫、事业宫等具体宫位，可以用紫微。手头有一件具体的事想判断时机，可以用奇门。你也可以指定只用其中一种。"
	case needsSource && wantsQuote && !containsAnyText([]string{message}, []string{"为什么", "为何", "白话", "解释一下", "怎么理解", "如何理解"}):
		answer = quoteForConversation(passages)
	default:
		prompt := "请用简洁自然的中文回应这条日常对话。对方分享心情时回应具体感受，可以给一个生活中可行的小建议。尊重只想聊聊的选择，不索要生辰、不排盘、不推断命运。"
		if kind == "explain_concept" {
			prompt = "你在讲解传统术数的通用概念。直接回答用户所问，每种方法讲清观察什么，需要时给明确标注的假设例子。检验反例时，逐项检查前提是否真的导出所声称的结论；不同取法分别说明。不要索要个人资料、读取个人命盘或编造书名章节和引文。"
			prompt += baziapp.ConceptTeachingNotes(message)
			prompt += ziweiapp.ConceptTeachingNotes(message)
		}
		messages := []llm.Message{}
		if priorWasConversation && len(st.RecentTurns) >= 2 {
			for _, turn := range st.RecentTurns[len(st.RecentTurns)-2:] {
				messages = append(messages, llm.Message{Role: turn.Role, Content: turn.Content})
			}
		}
		if needsSource {
			prompt += "\n下列段落由知识库检索取得，向用户说明出处时用书名、篇名。围绕提问用几句白话讲清本例评语的推理。用户只问评语的理由时，紧扣本例的因果关系；省略无关柱位和身世推断。片段可能截断，需要逐字引用时只用标明的可引用原句。若资料不足，说明缺少的依据。"
			for _, passage := range passages {
				book, chapter := passage.ClassicalReference()
				if book != "" && chapter != "" {
					prompt += fmt.Sprintf("\n《%s》〈%s〉资料片段：%s", book, chapter, passage.Content)
					if passage.Quote != "" {
						prompt += "\n可引用原句：" + passage.Quote
					}
				}
			}
		}
		messages = append(messages, llm.Message{Role: "user", Content: message})
		if e.manager.flash != nil {
			callCtx := tracing.WithEinoCallbackSpan(ctx, tracing.EinoCallbackSpanConfig{Name: "conversation_reply", Kind: tracing.KindLLM})
			text, _, err := e.manager.flash.Generate(callCtx, prompt, messages)
			if err != nil {
				return "conversation_error", "", err
			}
			answer = strings.TrimSpace(text)
		}
		if answer == "" {
			return "conversation_error", "", fmt.Errorf("普通对话未取得模型答复")
		}
	}
	err := emitEventWithTrace(ctx, sink, Event{Type: "text", Data: map[string]any{"content": answer}}, map[string]any{"turn_type": kind})
	return kind, answer, err
}

// quoteForConversation 只展示检索返回的章节和原文，避免模型凭记忆生成逐字引文。
func quoteForConversation(passages []mcp.Passage) string {
	for _, passage := range passages {
		quote := strings.TrimSpace(passage.Quote)
		book, chapter := passage.ClassicalReference()
		if quote != "" && book != "" && chapter != "" {
			return fmt.Sprintf("《%s》〈%s〉写道：“%s”", book, chapter, quote)
		}
	}
	return "这次没有查到可核对的原文和章节，暂时无法给出这条引文。"
}
