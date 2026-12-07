package adapter

import (
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/mcp"
)

func TestNormalizeBaziEvidencePlanLimitsStaticReferencesWithoutRetry(t *testing.T) {
	plan := normalizeBaziEvidencePlan(baziEvidencePlan{
		NeedRetrieval: true,
		Stage:         "static",
		QueryPackets: []baziQueryPacket{
			{Topic: "bingyao", Query: "滴天髓 病药 制化", SourceTier: "A"},
			{Topic: "geju", Query: "子平真诠 格局 月令 取格", SourceTier: "A"},
			{Topic: "tiaohou", Query: "穷通宝鉴 甲木 酉月 调候", SourceTier: "A"},
			{Topic: "poge", Query: "子平真诠 破格 败格", SourceTier: "A"},
		},
	}, baziCharterInput{}, baziAnalysisPlan{RetrievalStage: "static"})

	if len(plan.QueryPackets) != baziEvidenceInitialQueryBudget {
		t.Fatalf("query count = %d, want %d", len(plan.QueryPackets), baziEvidenceInitialQueryBudget)
	}
	if got := plan.QueryPackets[0].Topic; got != "bingyao" {
		t.Fatalf("query topic = %q, want first configured packet", got)
	}
}

func TestNormalizeBaziEvidencePlanCapsPlannerQueries(t *testing.T) {
	plan := normalizeBaziEvidencePlan(baziEvidencePlan{
		NeedRetrieval: true,
		QueryPackets: []baziQueryPacket{
			{Topic: "geju", Query: "子平真诠 格局 月令 取格"},
			{Topic: "tiaohou", Query: "穷通宝鉴 丙火 亥月 调候"},
			{Topic: "fuyi", Query: "滴天髓 扶抑 病药"},
		},
	}, baziCharterInput{}, baziAnalysisPlan{RetrievalStage: "static"})
	if len(plan.QueryPackets) != baziEvidenceInitialQueryBudget {
		t.Fatalf("planner query count = %d, want %d", len(plan.QueryPackets), baziEvidenceInitialQueryBudget)
	}
	if baziEvidenceQueryBudget != 3 {
		t.Fatalf("total evidence budget = %d, want 3", baziEvidenceQueryBudget)
	}
}

func TestNormalizeBaziEvidencePlanCanonicalizesTraceTopics(t *testing.T) {
	plan := normalizeBaziEvidencePlan(baziEvidencePlan{
		NeedRetrieval: true,
		QueryPackets: []baziQueryPacket{
			{Topic: "格局成败", Query: "子平真诠 偏印格 成败"},
			{Topic: "冬令调候", Query: "穷通宝鉴 甲木 亥月 调候"},
		},
	}, baziCharterInput{}, baziAnalysisPlan{RetrievalStage: "static"})
	if got, want := plan.QueryPackets[0].Topic, "geju"; got != want {
		t.Fatalf("first topic = %q, want %q", got, want)
	}
	if got, want := plan.QueryPackets[1].Topic, "tiaohou"; got != want {
		t.Fatalf("second topic = %q, want %q", got, want)
	}
}

func TestBuildEvidenceSupplementPlanSkipsToolFailures(t *testing.T) {
	plan := baziEvidencePlan{AllowReflection: true, Stage: "static", QueryPackets: []baziQueryPacket{{Topic: "geju", Query: "子平真诠 格局", PreferredSources: []string{"子平真诠"}}}}
	supplement := buildEvidenceSupplementPlan(plan, baziEvidenceBundle{DegradedTopics: []string{"geju"}})
	if supplement.NeedRetrieval {
		t.Fatalf("supplement = %#v, want no transport retry", supplement)
	}
}

func TestBuildEvidenceSupplementPlanUsesOneWidenedQuery(t *testing.T) {
	plan := baziEvidencePlan{AllowReflection: true, Stage: "static", QueryPackets: []baziQueryPacket{{Topic: "geju", Query: "子平真诠 格局", PreferredSources: []string{"子平真诠"}}}}
	supplement := buildEvidenceSupplementPlan(plan, baziEvidenceBundle{})
	if !supplement.NeedRetrieval || len(supplement.QueryPackets) != baziEvidenceSupplementQueryBudget {
		t.Fatalf("supplement = %#v", supplement)
	}
	if got := supplement.QueryPackets[0].Query; got != "子平真诠 geju 原文" {
		t.Fatalf("supplement query = %q", got)
	}
}

func TestCitationsFromKnowledgeResultRejectsBookLandingPages(t *testing.T) {
	result := map[string]any{"passages": []mcp.Passage{
		{Source: "knowledge://ref-bazi-qiongtong (穷通宝鉴)", Content: "穷通宝鉴 > 清代余春台"},
		{Source: "knowledge://ref-bazi-qiongtong-s001 (五行总论)", Content: "…丙火生于亥月，火气受制，取用须先察寒暖燥湿与全局通关，后文仍有补充。…", Quote: "丙火生于亥月，火气受制，取用须先察寒暖燥湿。"},
	}}
	citations, _ := passagesFromKnowledgeResult(result, baziQueryPacket{PreferredSources: []string{"穷通宝鉴"}})
	if len(citations) != 1 || citations[0].Classic != "穷通宝鉴" || citations[0].Chapter != "五行总论" {
		t.Fatalf("citations = %#v, want one substantive 穷通宝鉴 chapter", citations)
	}
	if got := citations[0].Quotes[0]; got != "丙火生于亥月，火气受制，取用须先察寒暖燥湿。" {
		t.Fatalf("citation quote = %q", got)
	}
}

func TestBaziEvidenceNeedsActionAtMostOnce(t *testing.T) {
	if !baziEvidenceNeedsAction(&baziInternalGraphState{}) {
		t.Fatal("first evidence action must be scheduled")
	}
	if baziEvidenceNeedsAction(&baziInternalGraphState{EvidenceAttempts: 1}) {
		t.Fatal("empty or failed evidence must not schedule another retrieval")
	}
}

func TestLimitCitationQuotesKeepsOnlyTwoPromptPassages(t *testing.T) {
	limited := limitCitationQuotes([]baziCitation{{Classic: "穷通宝鉴", Quotes: []string{"甲", "乙", "丙"}}}, 2)
	if len(limited) != 2 || limited[0].Quotes[0] != "甲" || limited[1].Quotes[0] != "乙" {
		t.Fatalf("limited citations = %#v, want first two quotes", limited)
	}
}

func TestKnowledgePassagesPreserveChapterAndSeparateUnquotedSnippets(t *testing.T) {
	result := map[string]any{"passages": []mcp.Passage{
		{Source: "knowledge://ref-bazi-ziping-s031 (三十一、论正官)", Content: "普通搜索会截断这段正文。"},
		{Source: "knowledge://ref-bazi-ziping-s031 (三十一、论正官)", Quote: "以刑冲破害为忌，则以生之护之为喜矣。"},
		{Source: "knowledge://ref-bazi-ziping-s032 (三十二、论正官取运)", Quote: "变化在人，不可泥也。"},
	}}
	quotes, background := passagesFromKnowledgeResult(result, baziQueryPacket{})
	if len(quotes) != 2 || quotes[0].Chapter != "三十一、论正官" || quotes[1].Chapter != "三十二、论正官取运" {
		t.Fatalf("lost chapter-level provenance: %#v", quotes)
	}
	if len(background) != 1 || background[0] != "《子平真诠》〈三十一、论正官〉 普通搜索会截断这段正文。" {
		t.Fatalf("legacy text should remain background: %#v", background)
	}
	if !shouldReflectOnBaziEvidence(baziEvidencePlan{AllowReflection: true}, baziEvidenceBundle{Background: background}) {
		t.Fatal("background alone is not a verified quotation")
	}
}

// 两项查询共享原文数量上限，同一章的不同句子也占用额度。
func TestPacketCitationCoverage(t *testing.T) {
	packets := []baziQueryPacket{{Topic: "甲", SourceTier: "A"}, {Topic: "乙"}}
	a := baziCitation{Classic: "书", Chapter: "甲章", Quotes: []string{"第一句"}}
	b := baziCitation{Classic: "书", Chapter: "甲章", Quotes: []string{"第二句"}}
	c := baziCitation{Classic: "书", Chapter: "乙章", Quotes: []string{"第三句"}}
	for _, second := range [][]baziCitation{{c}, nil, {a}} {
		bundle := baziEvidenceBundle{TopicBuckets: map[string][]baziCitation{}, CriticalTopicBuckets: map[string][]baziCitation{}}
		selectPacketCitations(&bundle, packets, [][]baziCitation{{a, b}, second}, 2)
		if citationCount(bundle.Citations) != 2 || len(second) > 0 && len(bundle.TopicBuckets["乙"]) != 1 {
			t.Fatal(bundle)
		}
	}
}
