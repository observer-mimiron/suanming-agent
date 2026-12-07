// 本文件属于原文检索层，按提问中的术数、书名和章名缩小已授权候选页。
// 未收录的指定来源返回空集合，页面内容与引文由检索器读取。
import type { IndexEntry } from "./types";

const BOOKS = [
  ["子平真诠", "ziping"], ["滴天髓", "ditiansui"], ["穷通宝鉴", "qiongtong"],
  ["三命通会", "sanming"], ["渊海子平", "yuanhai"], ["格局论命", "gelulunming"],
] as const;

const DOMAINS = [
  { slug: "qimen", tags: ["奇门", "奇门遁甲"], query: /奇门|值符|值使|九星八门|八门九星/ },
  { slug: "ziwei", tags: ["紫微", "紫微斗数"], query: /紫微|十四主星|命宫\s*(?:的)?\s*主星|四化飞星/ },
  { slug: "bazi", tags: ["八字", "子平"], query: /八字|四柱|子平/ },
];

// 去掉版面中的章节序号，保留“论正官”和“论正官取运”的区别。
function chapterTitle(title: string): string {
  return title.trim().replace(/^[（(]?[零〇一二三四五六七八九十百\d]+[）)、.．]\s*/, "");
}

/** qiongtongSectionTitle 将《穷通宝鉴》的干支月令或四时五行问法映射到该书实际使用的小节题名。 */
export function qiongtongSectionTitle(question: string): string | undefined {
  if (!question.includes("穷通宝鉴") || BOOKS.some(([book]) => book !== "穷通宝鉴" && question.includes(book))) return;
  const stem = question.match(/[甲乙丙丁戊己庚辛壬癸][木火土金水]/)?.[0];
  if (stem) {
    const branch = question.match(/([寅卯辰巳午未申酉戌亥子丑])月/)?.[1];
    const month = branch ? ["正", "二", "三", "四", "五", "六", "七", "八", "九", "十", "十一", "十二"]["寅卯辰巳午未申酉戌亥子丑".indexOf(branch)]
      : question.match(/(十二|十一|十|正|[二三四五六七八九])月/)?.[1];
    if (month) return month + "月" + stem;
    const season = question.match(/[春夏秋冬]/)?.[0];
    if (season) return "三" + season + stem;
  }
  const general = question.match(/([春夏秋冬])(?:天|季|月)?(?:之|的)?([木火土金水])/);
  if (general) return general[1] + "月之" + general[2];
}

/** entriesForDomains 按术数标签或既有 slug 限定可见页面，未知领域返回空集。 */
export function entriesForDomains(readable: IndexEntry[], names: string[]) {
  if (!names.length) return readable;
  return readable.filter((entry) => DOMAINS.some((d) => names.includes(d.slug)
    && (entry.slug.split("-").includes(d.slug) || d.tags.some((tag) => entry.tags?.includes(tag)))));
}

/** scopeClassicQuery 先限定书与术数，再识别指定章节；显式专员范围始终与查询求交。 */
export function scopeClassicQuery(question: string, readable: IndexEntry[], domain?: string | null) {
  const books = BOOKS.filter(([title]) => question.includes(title));
  const domains = DOMAINS.filter((domain) => domain.query.test(question));
  let entries = entriesForDomains(readable, domain ? [domain] : []);
  entries = entriesForDomains(entries, domains.map((d) => d.slug));
  if (books.length) {
    entries = entries.filter((entry) => books.some(([, id]) =>
      entry.slug.startsWith(`ref-bazi-${id}-s`) && /-s\d{3}$/.test(entry.slug),
    ));
  }
  const named = Array.from(question.matchAll(/《([^》]+)》/g), (match) => match[1]);
  const firstBook = named[0]?.split("·")[0];
  if (firstBook && !books.some(([title]) => firstBook === title || firstBook.startsWith(title + "评注"))) {
    entries = entries.filter((entry) => entry.tags?.includes(firstBook) && !entry.tags?.includes("目录"));
  }
  const chapter = question.match(/〈([^〉]+)〉/)?.[1] || named[0]?.split("·")[1]
    || named.slice(1).find((name) => !BOOKS.some(([title]) => name.includes(title)));
  let focus = question;
  for (const [book] of books) focus = focus.replaceAll(book, " ");
  if (firstBook) focus = focus.replace(firstBook, " ");
  focus = focus.replace(/[《》〈〉·]/g, " ").trim();
  if (chapter) {
    entries = entries.filter((entry) => chapterTitle(entry.title) === chapterTitle(chapter));
  } else if (books.length || firstBook) {
    // 全书各篇都可能提到所查章名；选最长完整匹配避免把“论正官取运”截成“论正官”。
    const matches = entries.map((entry) => {
      const title = chapterTitle(entry.title);
      const subject = title.startsWith("论") ? title.slice(1) : title;
      const direct = title.length >= 2 && focus.includes(title);
      const pattern = subject.length >= 2 && focus.includes(subject + "格");
      return { entry, length: direct ? title.length : pattern ? subject.length : 0 };
    });
    const best = Math.max(0, ...matches.map((match) => match.length));
    if (best) entries = matches.filter((match) => match.length === best).map((match) => match.entry);
  }
  return { entries, focus: focus || question };
}
