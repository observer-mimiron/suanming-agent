/**
 * 本文件属于检索层，负责可读页面的排序、上下文片段和可核对引文。
 * 调用方负责权限与范围，最终回答由问答层生成。
 *
 * Extracted from `query.ts` to separate search/ranking concerns from
 * LLM prompt building and answer generation.
 */

import { readWikiPage, readWikiPageWithFrontmatter } from "./wiki";
import { tokenize, buildCorpusStats, bm25Score } from "./bm25";
import { searchByVector } from "./embeddings";
import { searchWikiContent } from "./search";
import { qiongtongSectionTitle, scopeClassicQuery } from "./classic-scope";
import type { Principal } from "./auth";
import { callLLM, hasLLMKey } from "./llm";
import { MAX_CONTEXT_PAGES, RRF_K, BM25_FULLBODY_MAX_PAGES } from "./constants";
import { logger } from "./logger";
import type { IndexEntry } from "./types";

// ---------------------------------------------------------------------------
// Constants
// ---------------------------------------------------------------------------

/** If the wiki has this many or fewer pages, load all of them (no filtering). */
export const SMALL_WIKI_THRESHOLD = 5;

/** Maximum number of fusion candidates fed into the LLM re-ranking step. */
export const RERANK_CANDIDATE_POOL = MAX_CONTEXT_PAGES * 2;

/** Maximum characters of page body included as a snippet for re-ranking. */
export const RERANK_SNIPPET_CHARS = 800;

/** Maximum characters of page body returned in retrieval snippets. */
export const RETRIEVE_SNIPPET_CHARS = 320;

/** Maximum characters allowed in a complete quotation returned for display. */
export const RETRIEVE_QUOTE_CHARS = 160;

export const RERANK_PROMPT = `You are a wiki search assistant. Given a user's question and a set of candidate wiki pages (with content snippets), re-rank them by relevance to the question.

Judge each page on these criteria:
1. **Direct topic match** — Does the page directly address the question's topic?
2. **Conceptual relevance** — Does it contain background or context needed to answer the question?
3. **Citation potential** — Does it contain specific facts, data, or examples the answer should cite?

Think briefly about which pages best match these criteria, then return a JSON array of slug strings, most relevant first. You may omit pages that are clearly irrelevant. Maximum {max} slugs.

Format your response as a brief reasoning section followed by the JSON array on its own line. Example:

The question asks about backpropagation, which is directly covered by the backpropagation page. Neural networks and machine learning provide relevant context.
["backpropagation", "neural-networks", "machine-learning"]

Candidate pages:
{candidates}`;

// ---------------------------------------------------------------------------
// Best-snippet extraction
// ---------------------------------------------------------------------------

/**
 * Extract the window of `maxChars` from `content` that has the highest token
 * overlap with `queryTokens`.  Falls back to the first `maxChars` characters
 * when the content is shorter than the window or when no query tokens match.
 *
 * The function slides a character window across the content, stepping by
 * ~100-char increments, and picks the window whose tokenised text shares the
 * most tokens with the query.  This gives the re-ranker the most
 * query-relevant portion of each page rather than always the intro.
 */
export function extractBestSnippet(
  content: string,
  queryTokens: string[],
  maxChars: number,
): string {
  if (content.length <= maxChars || queryTokens.length === 0) {
    return content.slice(0, maxChars);
  }

  const lowerContent = content.toLowerCase();
  const exactTerms = [...new Set(queryTokens.map((token) => token.toLowerCase()))]
    .filter((token) => token.length >= 4)
    .sort((a, b) => b.length - a.length);
  for (const term of exactTerms) {
    const index = lowerContent.indexOf(term);
    if (index !== -1) {
      const start = Math.max(0, index - Math.floor(maxChars / 2));
      return content.slice(start, start + maxChars);
    }
  }

  const querySet = new Set(queryTokens);
  const step = 100;
  let bestStart = 0;
  let bestScore = -1;

  for (let start = 0; start <= content.length - maxChars; start += step) {
    const window = content.slice(start, start + maxChars);
    const windowTokens = tokenize(window);
    let score = 0;
    for (const tok of windowTokens) {
      if (querySet.has(tok)) {
        score += 1;
      }
    }
    if (score > bestScore) {
      bestScore = score;
      bestStart = start;
    }
  }

  return content.slice(bestStart, bestStart + maxChars);
}

/**
 * Extract one complete, short sentence from the readable page body for a
 * user-visible citation. Search snippets remain optimized for relevance and
 * may be clipped, so they must not be presented as original text.
 */
export function extractDisplayQuote(
  content: string,
  queryTokens: string[],
  maxChars: number = RETRIEVE_QUOTE_CHARS,
): string {
  const candidates = readableParagraphs(content)
    .flatMap((paragraph) => paragraph.split(/(?<=[。！？!?])|(?<=\.)\s+/u))
    .map((sentence) => sentence.trim())
    .filter((sentence) =>
      sentence.length >= 4
      && sentence.length <= maxChars
      && !sentence.includes("…")
      && !sentence.includes("...")
      && /[。！？!?.]$/.test(sentence)
      && !sentence.includes("]("),
    );
  if (candidates.length === 0) return "";

  const terms = queryTokens.map((token) => token.toLowerCase()).filter(Boolean);
  return candidates
    .map((sentence) => ({
      sentence,
      score: terms.reduce(
        (total, term) => total + (sentence.toLowerCase().includes(term) ? 1 : 0),
        0,
      ),
    }))
    .sort((a, b) => b.score - a.score)[0].sentence;
}

// 古籍导入时保留了排版折行及重复篇名；不让它们拼进正文，也不跨段造句。
function readableParagraphs(body: string): string[] {
  // 有的版本把篇名重复写作《正 官 论》，也有按排版拆成两行的正文。
  const heading = body.match(/^#\s+(.+)$/m)?.[1].replace(/[《》\s]/g, "");
  const text = body.split(/\r?\n/).map((line) => {
    const trimmed = line.trim();
    return /^[#>]/.test(trimmed) || trimmed.replace(/[《》\s]/g, "") === heading ? "" : line;
  }).join("\n");
  return text.split(/\n\s*\n| {2,}\n/)
    .map((paragraph) => paragraph.trim()
      .replace(/(?<=[\p{Script=Han}，、；：])\s*\n\s*(?=\p{Script=Han})/gu, "")
      .replace(/\s*\n\s*/g, " "))
    .filter(Boolean);
}

/** 对四柱完整且逐行列盘的命例，只取紧随该盘的第一段评语，避免混入同篇其他命例。 */
export function chartCaseParagraph(body: string, question: string) {
  const pillar = "[甲乙丙丁戊己庚辛壬癸]\\s*[子丑寅卯辰巳午未申酉戌亥]";
  const charts = [...question.matchAll(new RegExp(`(?:${pillar}[、，, \\t]*?){3}${pillar}`, "gu"))];
  if (charts.length !== 1) return;
  const pairs = charts[0][0].match(new RegExp(pillar, "gu"))!;
  const lines = pairs.map((pair) => [...pair.replace(/\s/g, "")].join("[ \\t]*")).join("[ \\t]*\\r?\\n[ \\t]*");
  const match = new RegExp(`^[ \\t]*${lines}[ \\t]*\\r?\\n`, "mu").exec(body);
  if (!match) return;
  const rest = body.slice(match.index + match[0].length).trimStart();
  const paragraph = rest.split(/\r?\n[ \t]*\r?\n|[ \t]{2,}\r?\n/u, 1)[0];
  if (!paragraph || /^[#>]/u.test(paragraph)) return;
  const commentary = readableParagraphs(paragraph)[0];
  if (commentary) return { chart: match[0].trim(), commentary };
}

// ---------------------------------------------------------------------------
// Reciprocal Rank Fusion (RRF)
// ---------------------------------------------------------------------------

/**
 * Combine two ranked result lists using Reciprocal Rank Fusion.
 *
 * For each slug appearing in either list, computes:
 *   `rrf_score = 1/(k + bm25_rank) + 1/(k + vector_rank)`
 *
 * where rank is the 1-based position and missing entries get rank = Infinity.
 * This avoids needing to normalize scores that live on different scales (BM25
 * vs cosine similarity).
 */
export function reciprocalRankFusion(
  bm25Results: Array<{ slug: string; score: number }>,
  vectorResults: Array<{ slug: string; score: number }>,
  k: number = RRF_K,
): Array<{ slug: string; score: number }> {
  // Build rank maps (1-based)
  const bm25Rank = new Map<string, number>();
  bm25Results.forEach((r, i) => bm25Rank.set(r.slug, i + 1));

  const vectorRank = new Map<string, number>();
  vectorResults.forEach((r, i) => vectorRank.set(r.slug, i + 1));

  // Collect all slugs from both lists
  const allSlugs = new Set([
    ...bm25Results.map((r) => r.slug),
    ...vectorResults.map((r) => r.slug),
  ]);

  const fused: Array<{ slug: string; score: number }> = [];
  for (const slug of allSlugs) {
    const br = bm25Rank.get(slug) ?? Infinity;
    const vr = vectorRank.get(slug) ?? Infinity;
    const rrfScore = 1 / (k + br) + 1 / (k + vr);
    fused.push({ slug, score: rrfScore });
  }

  fused.sort((a, b) => b.score - a.score);
  return fused;
}

export interface RetrievalPassage {
  slug: string;
  title: string;
  summary: string;
  snippet: string;
  /** Complete short quote when the source has a display-safe sentence. */
  quote?: string;
  score: number;
}

interface RankedSearchData {
  questionTokens: string[];
  fusedSlugs: string[];
}

// 《穷通宝鉴》一个页面常收多个日干、月份。只在指定小节内截取连续正文，
// 防止用同页另一个月份的句子解释本月，或在找不到该节时引用另一篇。
async function retrieveSeasonalSection(entries: IndexEntry[], title: string, limit: number): Promise<RetrievalPassage[]> {
  const passages: RetrievalPassage[] = [];
  for (const entry of entries) {
    const page = await readWikiPageWithFrontmatter(entry.slug);
    if (!page) continue;
    const body = page.body.replace(/^[#>].*$/gm, "").replace(/\s/g, "");
    const start = body.search(new RegExp("(?<![一二三四五六七八九十])" + title + "，"));
    if (start === -1) continue;
    const rest = body.slice(start + title.length);
    const next = rest.search(/(?:[春夏秋冬]月之[木火土金水]|(?:正|十一?|十二|[二三四五六七八九])月[甲乙丙丁戊己庚辛壬癸][木火土金水]|三[春夏秋冬][甲乙丙丁戊己庚辛壬癸][木火土金水])[，：]/);
    const snippet = (title + (next === -1 ? rest : rest.slice(0, next))).slice(0, RETRIEVE_SNIPPET_CHARS);
    const sentences = snippet.match(/[^。！？]+[。！？]/gu) ?? [];
    let quote = "";
    for (const sentence of sentences.slice(0, 3)) {
      if (quote.length + sentence.length > RETRIEVE_QUOTE_CHARS) break;
      quote += sentence;
    }
    passages.push({ slug: entry.slug, title: entry.title, summary: entry.summary, snippet,
      ...(quote ? { quote } : {}), score: 1 });
    if (passages.length >= limit) break;
  }
  return passages;
}

async function rankEntriesHybrid(
  question: string,
  entries: IndexEntry[],
  fullBody: boolean = true,
): Promise<RankedSearchData> {
  if (entries.length === 0 || !question.trim()) {
    return { questionTokens: [], fusedSlugs: [] };
  }

  const questionTokens = tokenize(question);
  const useFullBody = fullBody && entries.length <= BM25_FULLBODY_MAX_PAGES;
  const corpusStats = await buildCorpusStats(entries, { fullBody: useFullBody });

  const bm25Results = entries
    .map((entry) => ({
      slug: entry.slug,
      score: bm25Score(entry, questionTokens, corpusStats),
    }))
    .filter((item) => item.score > 0)
    .sort((a, b) => b.score - a.score)
    .slice(0, MAX_CONTEXT_PAGES * 2);

  const allowedSlugs = new Set(entries.map((e) => e.slug));
  let vectorResults: Array<{ slug: string; score: number }> = [];
  try {
    const raw = await searchByVector(question, MAX_CONTEXT_PAGES * 2);
    vectorResults = raw.filter((r) => allowedSlugs.has(r.slug));
  } catch (err) {
    logger.warn("query", "searchIndex vector search failed:", err);
  }

  const fusedSlugs =
    vectorResults.length > 0
      ? reciprocalRankFusion(bm25Results, vectorResults).map((r) => r.slug)
      : bm25Results.map((r) => r.slug);

  return { questionTokens, fusedSlugs };
}

/**
 * Retrieve hybrid-ranked wiki passages without running answer synthesis.
 *
 * This is the runtime-facing retrieval path: BM25 sparse scoring plus vector
 * similarity fused via RRF, returning short page snippets suitable for tools.
 */
export async function retrievePassages(
  question: string,
  entries: IndexEntry[],
  limit: number = 10,
  fullBody: boolean = true,
  principal: Principal | null = null,
  domain?: string | null,
): Promise<RetrievalPassage[]> {
  const normalizedLimit = Math.max(1, limit);
  const scoped = scopeClassicQuery(question, entries, domain);
  if (!scoped.entries.length) return [];
  const section = qiongtongSectionTitle(question);
  if (section) return retrieveSeasonalSection(scoped.entries, section, normalizedLimit);
  const { questionTokens, fusedSlugs: hybrid } = await rankEntriesHybrid(scoped.focus, scoped.entries, fullBody);
  let fusedSlugs = hybrid;
  // 大集合的 BM25 仅读索引摘要。保留正文短语召回，并与混合排序合并，
  // 不让仅命中元数据的搜索栏摘要覆盖真正从章节正文抽出的引文。
  if (scoped.entries.length > BM25_FULLBODY_MAX_PAGES) {
    const exact = await searchWikiContent(scoped.focus, normalizedLimit * 4,
      { agentId: "scope", slugs: scoped.entries.map((entry) => entry.slug) }, principal);
    fusedSlugs = reciprocalRankFusion(hybrid.map((slug) => ({ slug, score: 0 })), exact).map((r) => r.slug);
  }
  const snippetTokens = mergeSnippetQueryTerms(scoped.focus, questionTokens);
  if (fusedSlugs.length === 0) {
    return [];
  }

  const entryBySlug = new Map(scoped.entries.map((entry) => [entry.slug, entry]));
  const passages: RetrievalPassage[] = [];
  const chartPassages: RetrievalPassage[] = [];

  for (const [index, slug] of fusedSlugs.entries()) {
    if (passages.length >= normalizedLimit) {
      break;
    }
    const entry = entryBySlug.get(slug);
    if (!entry) {
      continue;
    }
    const page = await readWikiPageWithFrontmatter(slug);
    const matchingCase = page && chartCaseParagraph(page.body, question);
    const snippet = matchingCase ? (matchingCase.chart + "\n" + matchingCase.commentary).slice(0, RETRIEVE_SNIPPET_CHARS) : page
      ? extractBestSnippet(readableParagraphs(page.body).join("\n"), snippetTokens, RETRIEVE_SNIPPET_CHARS).replace(/\n+/g, " ").trim()
      : entry.summary;
    const quoteBody = matchingCase?.commentary ?? page?.body;
    const quote = quoteBody ? extractDisplayQuote(quoteBody, snippetTokens) : "";
    const passage = {
      slug,
      title: entry.title,
      summary: entry.summary,
      snippet: snippet || entry.summary,
      ...(quote ? { quote } : {}),
      score: fusedSlugs.length - index,
    };
    passages.push(passage);
    if (matchingCase) chartPassages.push(passage);
  }

  return chartPassages.length ? chartPassages : passages;
}

function mergeSnippetQueryTerms(question: string, questionTokens: string[]): string[] {
  const rawTerms = question
    .toLowerCase()
    .split(/\s+/)
    .map((term) => term.trim())
    .filter(Boolean);
  return Array.from(new Set([...rawTerms, ...questionTokens]));
}

/**
 * Search the wiki index to find the most relevant page slugs for a question.
 *
 * Phase 1: BM25 sparse scoring (always runs)
 * Phase 1b: Vector search (when an embedding provider is configured)
 * Phase 1c: RRF fusion of BM25 + vector results (when vector results exist)
 * Phase 2: LLM re-ranking of fusion candidates (if available) — sends
 *          candidate slugs with content snippets to the LLM for re-ordering,
 *          falls back to fusion ranking on failure.
 *
 * When `fullBody` is true (the default), BM25 indexes the full page content
 * from disk rather than just the title + summary from the index. This gives
 * much better recall for queries whose keywords only appear in the body.
 * Performance note: reads all pages from disk — fine for tens to low hundreds
 * of pages; vector search will replace this path later.
 */
export async function searchIndex(
  question: string,
  entries: IndexEntry[],
  fullBody: boolean = true,
): Promise<string[]> {
  const { questionTokens, fusedSlugs } = await rankEntriesHybrid(question, entries, fullBody);
  if (fusedSlugs.length === 0) {
    return [];
  }
  const rerankCandidates = fusedSlugs.slice(0, RERANK_CANDIDATE_POOL);

  // Phase 2 — LLM re-ranking of fusion candidates (if available)
  // Instead of sending the full wiki index, we send only the fusion candidates
  // with content snippets so the LLM can make quality relevance judgments.
  if (hasLLMKey() && rerankCandidates.length > 0) {
    try {
      // Load content snippets for each candidate
      const candidateLines: string[] = [];
      for (const slug of rerankCandidates) {
        const page = await readWikiPage(slug);
        const entry = entries.find((e) => e.slug === slug);
        const title = entry?.title ?? page?.title ?? slug;
        const summary = entry?.summary ?? "";
        const snippet = page
          ? extractBestSnippet(page.content, questionTokens, RERANK_SNIPPET_CHARS).replace(/\n+/g, " ").trim()
          : summary;
        candidateLines.push(`- slug: ${slug} | title: ${title} | snippet: ${snippet}`);
      }

      const candidatesText = candidateLines.join("\n");
      const prompt = RERANK_PROMPT
        .replace("{candidates}", candidatesText)
        .replace("{max}", String(MAX_CONTEXT_PAGES));
      const response = await callLLM(prompt, question);

      // Extract JSON array from response
      const jsonMatch = response.match(/\[[\s\S]*?\]/);
      if (jsonMatch) {
        const parsed = JSON.parse(jsonMatch[0]) as unknown;
        if (Array.isArray(parsed)) {
          const validSlugs = new Set(rerankCandidates);
          const rerankedSlugs = parsed
            .filter((s): s is string => typeof s === "string" && validSlugs.has(s))
            .slice(0, MAX_CONTEXT_PAGES);

          if (rerankedSlugs.length > 0) {
            return rerankedSlugs;
          }
        }
      }
    } catch (err) {
      logger.warn("query", "searchIndex LLM re-ranking failed:", err);
      // Fall through to fusion results
    }
  }

  return rerankCandidates.slice(0, MAX_CONTEXT_PAGES);
}

// ---------------------------------------------------------------------------
// Context building
// ---------------------------------------------------------------------------

/**
 * Build a context string from wiki pages.
 *
 * When `slugs` is provided, only those pages are loaded.
 * When omitted or empty, returns empty context.
 *
 * Each page header includes confidence and expiry metadata when available.
 * Expired, low-confidence, disputed, and superseded pages are annotated
 * with visible markers so the LLM can weight its citations accordingly.
 */
export async function buildContext(slugs?: string[]): Promise<{
  context: string;
  slugs: string[];
}> {
  if (!slugs || slugs.length === 0) {
    return { context: "", slugs: [] };
  }

  const LOW_CONFIDENCE_THRESHOLD = 0.5;

  // First pass: load all pages and build a supersedes reverse-lookup map.
  // If page B has `supersedes: page-a`, then page-a is superseded by page-b.
  const loadedPages: {
    slug: string;
    title: string;
    body: string;
    frontmatter: Record<string, string | string[] | number | boolean>;
  }[] = [];
  const supersededBy = new Map<string, string>();

  for (const slug of slugs) {
    const page = await readWikiPageWithFrontmatter(slug);
    if (page) {
      loadedPages.push(page);
      const supersedes = page.frontmatter.supersedes;
      if (typeof supersedes === "string" && supersedes) {
        supersededBy.set(supersedes, page.slug);
      }
    }
  }

  // Second pass: build context string with markers.
  const loadedSlugs: string[] = [];
  const parts: string[] = [];

  for (const page of loadedPages) {
    loadedSlugs.push(page.slug);

    // Build header with confidence, expiry, supersedes, verified, and sources metadata
    const headerParts = [`slug: ${page.slug}`];
    const confidence = page.frontmatter.confidence;
    if (typeof confidence === "number") {
      headerParts.push(`confidence: ${confidence}`);
    }
    const expiry = page.frontmatter.expiry;
    if (typeof expiry === "string" && expiry) {
      headerParts.push(`expires: ${expiry}`);
    }
    const supersedes = page.frontmatter.supersedes;
    if (typeof supersedes === "string" && supersedes) {
      headerParts.push(`supersedes: ${supersedes}`);
    }
    const validFrom = page.frontmatter.valid_from;
    if (typeof validFrom === "string" && validFrom) {
      headerParts.push(`verified: ${validFrom}`);
    }
    const sourceCountRaw = page.frontmatter.source_count;
    const sourceCount =
      typeof sourceCountRaw === "number"
        ? sourceCountRaw
        : typeof sourceCountRaw === "string"
          ? parseInt(sourceCountRaw, 10)
          : NaN;
    if (!isNaN(sourceCount) && sourceCount > 0) {
      headerParts.push(`sources: ${sourceCount}`);
    }

    let header = `=== Page: ${page.title} (${headerParts.join(", ")}) ===`;

    // Add markers for expired, low-confidence, disputed, superseded, and unsourced pages
    const markers: string[] = [];
    if (typeof expiry === "string" && expiry) {
      const expiryDate = new Date(expiry);
      if (!isNaN(expiryDate.getTime()) && expiryDate < new Date()) {
        markers.push("[EXPIRED — review before citing]");
      }
    }
    if (typeof confidence === "number" && confidence < LOW_CONFIDENCE_THRESHOLD) {
      markers.push("[LOW CONFIDENCE — treat as uncertain]");
    }
    if (page.frontmatter.disputed === true) {
      markers.push("[DISPUTED — claims under discussion]");
    }
    const replacementSlug = supersededBy.get(page.slug);
    if (replacementSlug) {
      markers.push(`[SUPERSEDED BY: ${replacementSlug}]`);
    }
    // Flag pages with no source provenance
    const hasSourceCount = !isNaN(sourceCount) && sourceCount > 0;
    const hasSourcesField =
      typeof page.frontmatter.sources === "string" &&
      page.frontmatter.sources.length > 0;
    if (!hasSourceCount && !hasSourcesField) {
      markers.push("[NO SOURCES — provenance unknown]");
    }
    if (markers.length > 0) {
      header += "\n" + markers.join("\n");
    }

    parts.push(`${header}\n${page.body}`);
  }

  return { context: parts.join("\n\n"), slugs: loadedSlugs };
}

// ---------------------------------------------------------------------------
// Page selection
// ---------------------------------------------------------------------------

/**
 * Select which wiki pages to load for answering a question.
 *
 * For small wikis (<= {@link SMALL_WIKI_THRESHOLD}), returns all pages.
 * For larger wikis, uses BM25 + LLM-based index search.
 *
 * When `scopeSlugs` is provided, entries are pre-filtered to only those
 * slugs before any search or selection logic runs.
 *
 * Exported so the streaming endpoint can reuse the same selection logic.
 */
export async function selectPagesForQuery(
  question: string,
  entries: IndexEntry[],
  scopeSlugs?: string[],
): Promise<string[]> {
  // Pre-filter entries when a scope is provided
  const effective = scopeSlugs
    ? (() => {
        const allowed = new Set(scopeSlugs);
        return entries.filter((e) => allowed.has(e.slug));
      })()
    : entries;

  if (effective.length <= SMALL_WIKI_THRESHOLD) {
    return effective.map((e) => e.slug);
  }

  const selected = await searchIndex(question, effective);

  // If no matches found, fall back to first N pages
  if (selected.length === 0) {
    return effective.slice(0, MAX_CONTEXT_PAGES).map((e) => e.slug);
  }

  return selected;
}
