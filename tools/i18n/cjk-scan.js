// Paste into a page (or run through a browser tool) to list visible CJK text and
// CJK in title / aria-label / placeholder / alt. Returns { count, hits }.
// Native language names in the language picker are allowed.
(() => {
  const cjk = /[぀-ヿ㐀-鿿！-～]/;
  const allowed = new Set(['繁體中文']);
  const hits = [];
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const text = node.textContent.trim();
    const el = node.parentElement;
    if (!text || !cjk.test(text) || allowed.has(text) || !el) continue;
    if (el.closest('script,style,noscript')) continue;
    hits.push({ where: el.tagName.toLowerCase() + (el.className ? '.' + String(el.className).split(' ')[0] : ''), text });
  }
  for (const el of document.querySelectorAll('[title],[aria-label],[placeholder],[alt],[data-tip]')) {
    for (const attr of ['title', 'aria-label', 'placeholder', 'alt', 'data-tip']) {
      const value = el.getAttribute(attr);
      if (value && cjk.test(value) && !allowed.has(value)) hits.push({ where: `${el.tagName.toLowerCase()}[${attr}]`, text: value });
    }
  }
  if (cjk.test(document.title)) hits.push({ where: 'title', text: document.title });
  return { count: hits.length, hits: hits.slice(0, 50) };
})();
