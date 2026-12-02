'use strict';
// 主题入口色盘图标与主题弹窗点击外部关闭回归测试。
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const dir = __dirname;
const html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');
const css = fs.readFileSync(path.join(dir, 'style.css'), 'utf8');
const js = fs.readFileSync(path.join(dir, 'appearance.js'), 'utf8');

let fails = 0;
function ok(name, cond, detail) {
  if (cond) {
    console.log('ok  ' + name);
    return;
  }
  fails++;
  console.error('FAIL ' + name + (detail ? ' ' + detail : ''));
}

// 1. 静态结构与样式：选色正方形色盘，无旧版文字与调色盘 SVG
const triggerMatch = html.match(/<button[^>]*id="appearance-open"[^>]*>([\s\S]*?)<\/button>/);
ok('顶部栏包含 #appearance-open 触发器', !!triggerMatch);
const triggerHtml = triggerMatch ? triggerMatch[0] : '';
const triggerInner = triggerMatch ? triggerMatch[1] : '';
ok('顶部四个图标按钮保留 aria-label 且不显示悬停 title 提示',
  /aria-label="主题"/.test(triggerHtml) &&
  !/\btitle=/.test(triggerHtml) &&
  !/id="btn-(?:refresh|settings|guide)"[^>]*\btitle=/.test(html) &&
  !/\btitle=[^>]*id="btn-(?:refresh|settings|guide)"/.test(html)
);
ok('主题触发器使用 .appearance-swatch 选色色盘', /class="appearance-swatch"/.test(triggerInner));
ok('主题触发器移除旧版调色盘 SVG 与文字标签', !/<svg\b/.test(triggerInner) && !/>主题</.test(triggerInner));
ok('窄屏不再隐藏触发器内 span', !/@media\s*\(max-width:\s*440px\)\s*\{\s*\.appearance-trigger\s*>\s*span\s*\{\s*display:\s*none/.test(css));
ok('色盘样式为随主题联动的斜切双色方块', /\.appearance-swatch\s*\{[\s\S]*?width:\s*16px;\s*height:\s*16px;[\s\S]*?linear-gradient\(135deg,\s*var\(--bg\)[\s\S]*?var\(--green\)/.test(css));
ok('右侧刷新/设置/指引均为语义 button 且内嵌统一 16px SVG 图标',
  /<button[^>]*id="btn-refresh"[^>]*>[\s\S]*?<svg class="toolbar-icon"/.test(html) &&
  /<button[^>]*id="btn-settings"[^>]*>[\s\S]*?<svg class="toolbar-icon"/.test(html) &&
  /<button[^>]*id="btn-guide"[^>]*>[\s\S]*?<svg class="toolbar-icon"/.test(html)
);
ok('顶部栏图标具备统一悬停微动效与减少动效降级',
  /\.iconbtn-refresh:hover \.toolbar-icon/.test(css) &&
  /\.iconbtn-settings:hover \.toolbar-icon/.test(css) &&
  /\.iconbtn-guide:hover \.toolbar-icon/.test(css) &&
  /prefers-reduced-motion:\s*reduce[\s\S]*?\.toolbar-icon/.test(css)
);

// 2. 行为测试：点击弹窗外部关闭、点击弹窗内部（含 padding）和内部拖出均不关闭
function makeElement(id, rect) {
  const listeners = new Map();
  const attrs = new Map();
  const el = {
    id,
    open: false,
    hidden: false,
    disabled: false,
    inert: false,
    textContent: '',
    value: '',
    dataset: {},
    style: { setProperty() {}, removeProperty() {} },
    classList: { remove() {}, toggle() { return false; } },
    addEventListener(type, fn) {
      if (!listeners.has(type)) listeners.set(type, []);
      listeners.get(type).push(fn);
    },
    dispatch(type, event) {
      for (const fn of listeners.get(type) || []) fn(event);
    },
    getBoundingClientRect() { return rect || { left: 0, top: 0, right: 0, bottom: 0 }; },
    setAttribute(k, v) { attrs.set(k, String(v)); },
    getAttribute(k) { return attrs.get(k) ?? null; },
    removeAttribute(k) { attrs.delete(k); },
    querySelector() { return makeElement(id + '-child'); },
    querySelectorAll() { return []; },
    focus() {},
    showModal() { this.open = true; },
    close() {
      if (!this.open) return;
      this.open = false;
      this.dispatch('close', { target: this });
    },
    replaceChildren() {},
    setPointerCapture() {},
  };
  return el;
}

const panel = makeElement('appearance-panel', { left: 100, top: 120, right: 420, bottom: 420 });
const elements = new Map([['appearance-panel', panel]]);
const getEl = id => {
  if (!elements.has(id)) elements.set(id, makeElement(id));
  return elements.get(id);
};

const ctx = {
  window: { ezAppearanceBoot: { schema: 1, mode: 'light', palette: '', active: '', skins: [] } },
  document: {
    documentElement: { dataset: {}, style: { setProperty() {}, removeProperty() {} } },
    getElementById: getEl,
  },
  matchMedia: () => ({ matches: false, addEventListener() {} }),
  ResizeObserver: class { observe() {} },
  SetAppearanceFrame: async () => {},
  SaveAppearance: async () => {},
  GetAppearanceImage: async () => '',
  crypto: { getRandomValues: arr => arr },
  Option: class {},
  Map, Set, Array, Object, Number, String, JSON, Math, Promise, Error, Uint8Array,
};
ctx.globalThis = ctx;
vm.runInNewContext(js, ctx);

const openBtn = getEl('appearance-open');
openBtn.dispatch('click', { target: openBtn });
ok('点击色盘打开主题弹窗', panel.open === true);

// 点击弹窗内部 padding（target 为 panel，但坐标在矩形内）
panel.dispatch('pointerdown', { target: panel, clientX: 108, clientY: 128 });
panel.dispatch('click', { target: panel, clientX: 108, clientY: 128 });
ok('点击主题弹窗内部空白边距不关闭', panel.open === true);

// 点击弹窗内部子元素
const child = makeElement('theme-btn');
panel.dispatch('pointerdown', { target: child, clientX: 200, clientY: 200 });
panel.dispatch('click', { target: child, clientX: 200, clientY: 200 });
ok('点击主题弹窗内部按钮不关闭', panel.open === true);

// 在弹窗内部按下并拖到外部释放（不误关）
panel.dispatch('pointerdown', { target: child, clientX: 200, clientY: 200 });
panel.dispatch('click', { target: panel, clientX: 20, clientY: 20 });
ok('从主题弹窗内部拖到外部释放不误关', panel.open === true);

// 直接点击主题弹窗外部蒙层区域 → 自动关闭
panel.dispatch('pointerdown', { target: panel, clientX: 20, clientY: 20 });
panel.dispatch('click', { target: panel, clientX: 20, clientY: 20 });
ok('点击主题弹窗以外区域自动关闭', panel.open === false);

// 再次打开后，右下方外部点击同样关闭
openBtn.dispatch('click', { target: openBtn });
panel.dispatch('pointerdown', { target: panel, clientX: 460, clientY: 460 });
panel.dispatch('click', { target: panel, clientX: 460, clientY: 460 });
ok('点击主题弹窗右下方外部区域同样自动关闭', panel.open === false);

if (fails) {
  console.error(`appearance: ${fails} failed`);
  process.exit(1);
}
console.log('appearance: color-picker swatch trigger and outside-click close passed');
