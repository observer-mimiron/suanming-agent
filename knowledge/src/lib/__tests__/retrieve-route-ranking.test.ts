import {describe, expect, it} from "vitest";
import {scopeClassicQuery} from "../classic-scope";
import {chartCaseParagraph, extractDisplayQuote} from "../query-search";

const pages = [
  {slug: "ref-bazi-ziping", title: "子平真诠评注", summary: "书籍目录"},
  {slug: "ref-bazi-ziping-part1", title: "分卷目录", summary: "分卷"},
  {slug: "ref-bazi-ziping-s003", title: "一、原书序文", summary: "论正官 论正官取运"},
  {slug: "ref-bazi-ziping-s031", title: "三十一、论正官", summary: "正官"},
  {slug: "ref-bazi-ziping-s032", title: "三十二、论正官取运", summary: "正官"},
  {slug: "ref-bazi-sanming-s041", title: "论正官", summary: "正官"},
];

describe("限定古籍原文检索范围", () => {
  it("指定书籍时只使用该书的章节", () => {
    expect(scopeClassicQuery("子平真诠 月令格局", pages).entries.map((p) => p.slug)).toEqual([
      "ref-bazi-ziping-s003", "ref-bazi-ziping-s031", "ref-bazi-ziping-s032",
    ]);
  });
  it.each([
    ["子平真诠 论正官", "ref-bazi-ziping-s031"],
    ["子平真诠里对正官格有什么论述？", "ref-bazi-ziping-s031"],
    ["请引《子平真诠·论正官取运》原文", "ref-bazi-ziping-s032"],
    ["《子平真诠》〈论正官取运〉", "ref-bazi-ziping-s032"],
  ])("优先保留实际指定的章节 %s", (question, slug) => {
    expect(scopeClassicQuery(question, pages).entries.map((p) => p.slug)).toEqual([slug]);
  });
  it.each(["紫微斗数 命宫 主星", "命宫主星", "奇门 值符", "值使落宫", "《子平真诠》〈论星际迁移〉", "《未收录的书》正官"])(
    "未收录的术数、书籍或指定章节不返回八字候选 %s", (q) => expect(scopeClassicQuery(q, pages).entries).toEqual([]),
  );
  it("允许新收录且可读的同领域资料", () => {
    const ziwei = {slug: "ziwei-stars", title: "命宫主星", summary: "", tags: ["紫微斗数"]};
    expect(scopeClassicQuery("紫微斗数 命宫主星", [...pages, ziwei]).entries).toEqual([ziwei]);
    expect(scopeClassicQuery("事业", [...pages, ziwei], "ziwei").entries).toEqual([ziwei]);
    expect(scopeClassicQuery("子平真诠 论正官", [...pages, ziwei], "ziwei").entries).toEqual([]);
  });
  it("去掉标题和排版折行，保留连续的原句", () => {
    const body = "# 三十一、论正官\n\n> 清·某\n\n三十一、论正官  \n原文前\n半句和后半句。\n\n只有断句";
    expect(extractDisplayQuote(body, ["后半句"])).toBe("原文前半句和后半句。");
    expect(extractDisplayQuote("# 标题\n\n没有收录完的引文", ["引文"])).toBe("");
    expect(extractDisplayQuote("# 论阴阳\n\n《论 阴 阳》\n阴见阳；阳见阴。", ["阳"])).toBe("阴见阳；阳见阴。");
  });
});

it("按提问中的四柱取本例评语，跨行拼回原句且不混入邻例", () => {
  const body = "前例评语。\n甲 子  \n乙 丑  \n丙 寅  \n丁 卯 \n本例的第\n一句。第二句也属于本例。  \n后例评语。";
  expect(chartCaseParagraph(body, "甲子、乙丑、丙寅、丁卯，为什么？")).toEqual({chart: "甲 子  \n乙 丑  \n丙 寅  \n丁 卯", commentary: "本例的第一句。第二句也属于本例。"});
  expect(chartCaseParagraph(body, "丙寅日为什么？")).toBeUndefined();
  expect(chartCaseParagraph(body, "甲子乙丑丙寅丁卯和戊辰己巳庚午辛未比较")).toBeUndefined();
  expect(chartCaseParagraph(body, "戊辰己巳庚午辛未")).toBeUndefined();
});
