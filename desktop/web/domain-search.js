"use strict";

// Intercept only a user-initiated paste. A copied URL may carry a session
// identifier in the path, user info or query. Never insert it into the input.
// null preserves ordinary text editing, "" rejects an invalid link.
function pastedDomain(value) {
  const text=value.trim();
  if(!/[\/?#@]/.test(text))return null;
  if(/[\r\n]/.test(text))return "";
  try {
    const url=new URL(/^(?:[a-z][a-z+.-]*:)?\/\//i.test(text)?text:"https://"+text,"https://example.invalid");
    if(!["https:","http:"].includes(url.protocol))return "";
    return url.hostname.replace(/\.$/,"");
  } catch {return ""}
}

function installDomainPaste(field) {
  field.addEventListener("paste",event=>{
    const host=pastedDomain(event.clipboardData?.getData("text/plain")||"");
    if(host===null)return;
    event.preventDefault();
    field.value=host.length<=field.maxLength?host:"";
    field.dispatchEvent(new Event("input",{bubbles:true}));
  });
}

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
