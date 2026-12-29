"use strict";

// Purely local. Pasting a link never navigates or resolves the hostname.
function domainMatches(rules, groups, text) {
  let query = text.trim().toLowerCase();
  if (/^(?:https?:\/\/|\/\/)/.test(query)) {
    try {
      query = new URL(query, "https://example.invalid").hostname.replace(/\.$/, "");
    } catch { return []; }
  }
  const terms = query.split(/\s+/).filter(Boolean);
  return rules.map(rule => {
    const {host,group} = rule;
    const label = (groups[group] || "").toLowerCase();
    let score = 0;
    const ranges = [];
    for (const term of terms) {
      const start = host.indexOf(term);
      if (start >= 0) {
        score += host === term ? 100 : start === 0 ? 70 : host[start - 1] === "." ? 55 : 30;
        ranges.push([start, start + term.length]);
      } else if (term.endsWith("." + host)) {
        score += 12;
      } else if (!label.includes(term) && !group.includes(term)) {
        return null;
      }
    }
    ranges.sort((a,b) => a[0]-b[0]);
    return {...rule, score, ranges};
  }).filter(Boolean).sort((a,b) => b.score - a.score);
}
