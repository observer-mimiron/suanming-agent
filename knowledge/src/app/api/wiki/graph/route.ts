// 本文件属于知识图谱的 HTTP 读取层，返回可见页面之间的实际链接。
// 索引缺失时现场读取正文，不在请求中写入索引。
import {type NextRequest, NextResponse} from "next/server";
import {isAgentScopedType, listReadableWikiPages, readWikiPageWithFrontmatter} from "@/lib/wiki";
import {extractWikiLinks, ownerToTenant} from "@/lib/links";
import {listCommonsPages} from "@/lib/commons";
import {expandMineScope, resolveScope} from "@/lib/search";
import {getPrincipal} from "@/lib/auth";
import {getBacklinkIndex} from "@/lib/backlink-index";
import {getErrorMessage} from "@/lib/errors";
import {logger} from "@/lib/logger";
import {entriesForDomains} from "@/lib/classic-scope";

interface GraphNode {
  id: string;
  label: string;
  /** Canonical tenant for the node, so clicks navigate to `/u/<tenant>/<slug>`. */
  tenant: string;
  linkCount: number;
  tags: string[];
}

interface GraphEdge {
  source: string;
  target: string;
}

/** GET 返回包含反向索引和原始正文两种读法的同一个可见链接图。 */
export async function GET(req: NextRequest) {
  try {
    const params = new URL(req.url).searchParams;
    const scopeParam = params.get("scope") || undefined;
    const principal = await getPrincipal();
    const expanded = expandMineScope(scopeParam, principal);

    let pages;
    if (expanded) {
      const resolved = await resolveScope(expanded);
      const scopeSet = new Set(resolved?.slugs ?? []);
      pages = (await listReadableWikiPages(principal)).filter(
        (p) => scopeSet.has(p.slug) && !isAgentScopedType(p.type),
      );
    } else {
      pages = await listCommonsPages();
    }
    const domain = params.get("domain");
    if (domain) pages = entriesForDomains(pages, [domain]);
    const slugSet = new Set(pages.map((p) => p.slug));

    // ponytail: build nodes from IndexEntry (no content read).
    const nodes: GraphNode[] = pages.map((p) => ({
      id: p.slug,
      label: p.title,
      tenant: ownerToTenant(p.owner),
      linkCount: 0, // computed below
      tags: p.tags ?? [],
    }));

    const edges: GraphEdge[] = [];
    const backlinks = await getBacklinkIndex();
    if (backlinks) {
      for (const [target, sources] of Object.entries(backlinks)) {
        if (!slugSet.has(target)) continue;
        for (const src of sources) {
          if (slugSet.has(src) && src !== target) {
            edges.push({ source: src, target });
          }
        }
      }
    } else {
      // 普通章节同样可以互相引用。与反向索引一致，每一对页面只产生一条有向边。
      for (const p of pages) {
        const wp = await readWikiPageWithFrontmatter(p.slug);
        if (!wp) continue;
        const targets = new Set(extractWikiLinks(wp.body).map((link) => link.targetSlug));
        for (const target of targets) {
          if (slugSet.has(target) && target !== p.slug) {
            edges.push({ source: p.slug, target });
          }
        }
      }
    }

    // Compute linkCount from edges
    const countMap = new Map<string, number>();
    for (const edge of edges) {
      countMap.set(edge.source, (countMap.get(edge.source) ?? 0) + 1);
      countMap.set(edge.target, (countMap.get(edge.target) ?? 0) + 1);
    }
    for (const node of nodes) {
      node.linkCount = countMap.get(node.id) ?? 0;
    }

    return NextResponse.json({ nodes, edges });
  } catch (error) {
    logger.error("wiki", "Graph API error", error);
    return NextResponse.json(
      {
        error: getErrorMessage(error),
      },
      { status: 500 },
    );
  }
}
