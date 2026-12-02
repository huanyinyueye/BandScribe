// One styled hover tooltip for the whole page, in place of the browser's
// slow native one: any element with a title shows it after a short rest.
// The title moves to data-tip while shown so the native tooltip stays away.

const DELAY = 250;

export function installTooltips() {
  const tip = document.createElement('div');
  tip.className = 'tip';
  tip.setAttribute('role', 'tooltip');
  document.body.appendChild(tip);
  let target: HTMLElement | null = null;
  let timer = 0;

  const hide = () => {
    window.clearTimeout(timer);
    tip.classList.remove('show');
    if (target?.dataset.tip != null) {
      if (!target.hasAttribute('title')) target.setAttribute('title', target.dataset.tip);
      delete target.dataset.tip;
    }
    target = null;
  };

  const show = (element: HTMLElement) => {
    const text = element.dataset.tip;
    if (!text) return;
    tip.textContent = text;
    tip.classList.add('show');
    const box = element.getBoundingClientRect();
    const width = tip.offsetWidth, height = tip.offsetHeight;
    let top = box.top - height - 8;
    if (top < 4) top = box.bottom + 8;
    const left = Math.max(4, Math.min(window.innerWidth - width - 4, box.left + box.width / 2 - width / 2));
    tip.style.transform = `translate(${Math.round(left)}px, ${Math.round(top)}px)`;
  };

  document.addEventListener('pointerover', (event) => {
    const element = (event.target as Element | null)?.closest<HTMLElement>('[title]');
    if (!element || element === target) return;
    hide();
    const text = element.getAttribute('title');
    if (!text) return;
    target = element;
    element.dataset.tip = text;
    element.removeAttribute('title');
    timer = window.setTimeout(() => { if (target === element) show(element); }, DELAY);
  });
  document.addEventListener('pointerout', (event) => {
    if (target && !target.contains(event.relatedTarget as Node | null)) hide();
  });
  document.addEventListener('pointerdown', hide, true);
  window.addEventListener('blur', hide);
}
