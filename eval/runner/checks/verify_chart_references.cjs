// 本文件属于评测资料核验层，从锁定版本的参考排盘软件重算题集里的结构化命盘事实。
// 核验输入、字段和版本，不调用被测 Agent，也不参与开放建议评分。
const fs = require("node:fs");
const path = require("node:path");
const assert = require("node:assert/strict");

const { createRequire } = require("node:module");

// 有些包不导出 package.json。从实际模块入口向上读取其自己的版本清单。
function checkVersion(entry, name, version) {
  for (let dir = path.dirname(entry); dir !== path.dirname(dir); dir = path.dirname(dir)) {
    const file = path.join(dir, "package.json");
    if (!fs.existsSync(file)) continue;
    const pkg = JSON.parse(fs.readFileSync(file, "utf8"));
    if (pkg.name !== name) continue;
    assert.equal(pkg.version, version, name + " 版本不符");
    return;
  }
  throw new Error(name + " 缺少版本清单");
}
const iztroEntry = require.resolve("iztro");
const liteEntry = createRequire(iztroEntry).resolve("lunar-lite");
checkVersion(iztroEntry, "iztro", "2.6.5");
checkVersion(liteEntry, "lunar-lite", "0.2.9");
checkVersion(createRequire(liteEntry).resolve("lunar-typescript"), "lunar-typescript", "1.8.7");
checkVersion(require.resolve("lunar-javascript"), "lunar-javascript", "1.7.7");

const { Solar } = require("lunar-javascript");
const { astro } = require("iztro");

function chartFields(input) {
  const match = /^(\d{4})-(\d{2})-(\d{2}) (\d{2}):(\d{2})$/.exec(input.solar);
  assert.ok(match, "日期格式无效");
  const [year, month, day, hour, minute] = match.slice(1).map(Number);
  assert.equal(input.place, "香港");
  assert.ok(["男", "女"].includes(input.gender));
  const lunar = Solar.fromYmdHms(year, month, day, hour, minute, 0).getLunar();
  const e = lunar.getEightChar();
  const z = astro.bySolar([year, month, day].join("-"), Math.floor((hour + 1) / 2), input.gender, true, "zh-CN");
  const fields = {
    柱: [e.getYear(), e.getMonth(), e.getDay(), e.getTime()].join("、"),
    年柱: e.getYear(), 月柱: e.getMonth(), 日柱: e.getDay(), 时柱: e.getTime(), 日主: e.getDayGan(),
    日支: e.getDayZhi(), 月令: e.getMonthZhi(), 生肖: lunar.getYearShengXiaoExact(),
    月干十神: e.getMonthShiShenGan(), 年干十神: e.getYearShiShenGan(), 时干十神: e.getTimeShiShenGan(),
    月支藏干: e.getMonthHideGan().join("、"), 农历: lunar.getMonthInChinese() + "月" + lunar.getDayInChinese(),
    命宫: z.earthlyBranchOfSoulPalace, 身宫: z.earthlyBranchOfBodyPalace, 五行局: z.fiveElementsClass,
    命主: z.soul, 身主: z.body,
  };
  for (const palace of z.palaces) {
    const stars = palace.majorStars.map(star => star.name).join("、");
    fields[palace.name + "盘面"] = palace.earthlyBranch + "宫，主星" + (stars || "为空（本宫没有十四主星）");
  }
  return fields;
}

const dataset = JSON.parse(fs.readFileSync(path.join(__dirname, "../../datasets/agent-eval.json"), "utf8"));
let checked = 0;
let fieldCount = 0;
const inputs = new Set();
for (const c of dataset.cases) {
  if (!c.source.input && !c.source.fields) continue;
  assert.ok(c.source.input && Object.keys(c.source.fields || {}).length, c.id + " 缺少输入或期望事实");
  const actual = chartFields(c.source.input);
  for (const [field, expected] of Object.entries(c.source.fields)) {
    assert.equal(actual[field], expected, c.id + " " + field);
    assert.ok(c.source.observation.includes(field + "=" + expected), c.id + " 评阅依据与期望字段不一致");
    fieldCount++;
  }
  inputs.add(JSON.stringify(c.source.input));
  checked++;
}
assert.ok(checked, "没有可核验的命盘样例");
console.log(`重算 ${checked} 题、${inputs.size} 个不同的目标出生输入、${fieldCount} 项字段，全部一致。`);
