// The staff manual (docs/*.md) as a set of lessons: every "## " chapter is one lesson, its "### " parts are sections.
// Only the Markdown the manual uses is understood; scripts/e2e_ui.py opens every lesson and fails on leftovers.

export interface Section { slug: string; title: string; lines: string[] }
export interface Chapter { slug: string; title: string; part: string; sections: Section[] }
export interface Hit { chapter: Chapter; section: Section; snippet: string }

// Same anchors as GitHub makes, so links inside the .md files work both there and here.
const slugOf = (title: string) => title.toLowerCase().replace(/[^\p{L}\p{N}_\s-]/gu, "").trim().replace(/\s/g, "-");

export function parseManual(text: string): Chapter[] {
  const chapters: Chapter[] = [];
  let part = "";
  // the marked blocks make sense only in the file itself (for example, a table to fill in before printing)
  const body = text.replace(/\r\n/g, "\n").replace(/<!-- file-only -->[\s\S]*?<!-- \/file-only -->/g, "");
  for (const line of body.split("\n")) {
    const [, marks, title] = /^(#{1,3}) (.+)$/.exec(line) ?? [];
    if (marks === "#") part = chapters.length || part ? title : "\n"; // the first "# " is the name of the manual
    else if (marks === "##") {
      if (part !== "\n") chapters.push({ slug: slugOf(title), title, part, sections: [{ slug: "", title: "", lines: [] }] });
    } else if (part !== "\n" && chapters.length) {
      const { sections } = chapters[chapters.length - 1];
      if (marks) sections.push({ slug: slugOf(title), title, lines: [] });
      else sections[sections.length - 1].lines.push(line);
    }
  }
  return chapters;
}

// chaptersFor keeps the parts meant for the role, in the given order. Chapters like "Exercises" have a section
// per role named as the part: those of the other roles are dropped as well.
export function chaptersFor(all: Chapter[], parts: string[]): Chapter[] {
  const known = new Set(all.map((c) => c.part));
  return parts.flatMap((p) => all.filter((c) => c.part === p))
    .map((c) => ({ ...c, sections: c.sections.filter((s) => !known.has(s.title) || parts.includes(s.title)) }));
}

export function find(chapters: Chapter[], slug: string): { chapter: Chapter; section: Section } | null {
  for (const chapter of chapters) if (chapter.slug === slug) return { chapter, section: chapter.sections[0] };
  for (const chapter of chapters) {
    const section = chapter.sections.find((s) => s.slug && s.slug === slug);
    if (section) return { chapter, section };
  }
  return null;
}

const plain = (lines: string[]) =>
  lines.filter((l) => !/^(!\[|<|\| ?---|---)/.test(l)).join(" ")
    .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1").replace(/[*`]/g, "").replace(/[>|]/g, " ").replace(/\s+/g, " ").trim();
// one length in, one length out: positions in the folded text are used to cut the snippet from the original
const fold = (s: string) => s.toLowerCase().replace(/ё/g, "е").replace(/[‘’ʻʼ`]/g, "'");

export function search(chapters: Chapter[], query: string): Hit[] {
  // endings are cut off long words, so "отменить заявку" finds "отмените заявки"
  const words = (fold(query).match(/[\p{L}\p{N}']+/gu) ?? []).map((w) => (w.length > 5 ? w.slice(0, -2) : w.length > 4 ? w.slice(0, -1) : w));
  if (!words.length || words.join("").length < 2) return [];
  const hits: (Hit & { rank: number })[] = [];
  for (const chapter of chapters)
    for (const section of chapter.sections) {
      const text = plain(section.lines);
      const title = fold(`${chapter.title} ${section.title}`);
      const body = fold(text);
      if (!words.every((w) => title.includes(w) || body.includes(w))) continue;
      const at = Math.max(0, Math.min(...words.map((w) => body.indexOf(w)).filter((i) => i >= 0), body.length));
      const from = at < 40 || at === body.length ? 0 : text.lastIndexOf(" ", at - 30) + 1;
      hits.push({
        chapter, section, rank: words.filter((w) => fold(section.title || chapter.title).includes(w)).length,
        snippet: (from ? "…" : "") + text.slice(from, from + 150).trim() + (from + 150 < text.length ? "…" : ""),
      });
    }
  return hits.sort((a, b) => b.rank - a.rank);
}
