(function () {
  'use strict';

  const byId = id => document.getElementById('appearance-' + id);
  const root = document.documentElement;
  const system = matchMedia('(prefers-color-scheme: dark)');
  const plain = matchMedia('(forced-colors: active), (prefers-reduced-transparency: reduce)');
  const panel = byId('panel');
  const themeOptions = panel.querySelectorAll('[data-theme-mode]');
  // Wallpaper themes are paused for this release. Keep saved skins available to the editor.
  const skinEditorEnabled = false;
  const dialog = byId('editor');
  const stage = byId('wallpaper');
  const wallpaper = stage.querySelector('img');
  const preview = byId('preview');
  const previewImage = byId('preview-image');
  const cache = new Map();
  const clone = value => JSON.parse(JSON.stringify(value));
  const clamp = (n, min, max) => Math.max(min, Math.min(max, n));
  const blankPicture = () => ({asset: '', fit: 'cover', x: .5, y: .5, zoom: 1, rotation: 0});
  const makeID = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), n => n.toString(16).padStart(2, '0')).join('');
  let state = window.ezAppearanceBoot;
  state.skins = state.skins || [];
  let draft = null, uploads = null, drag = null, busy = false, importing = false;
  let windowRevision = 0, previewRevision = 0, importRevision = 0;
  let shownPicture = null, previewPicture = null, frameTheme = '';

  function effective(mode) {
    return mode === 'dark' || (mode === 'system' && system.matches) ? 'dark' : 'light';
  }

  function choosePicture(skin, slot) {
    if (!skin) return null;
    const other = slot === 'dark' ? 'light' : 'dark';
    return skin[slot].asset ? skin[slot] : skin[other].asset ? skin[other] : null;
  }

  function geometry(container, img, picture) {
    if (!picture || !img.naturalWidth) return null;
    const turned = picture.rotation % 180 !== 0;
    const iw = turned ? img.naturalHeight : img.naturalWidth;
    const ih = turned ? img.naturalWidth : img.naturalHeight;
    const width = container.clientWidth;
    const height = container.clientHeight;
    if (!(width && height)) return null;
    const scale = (picture.fit === 'contain' ? Math.min : Math.max)(width / iw, height / ih) * picture.zoom;
    return {width, height, scale, dx: Math.max(0, iw * scale - width), dy: Math.max(0, ih * scale - height)};
  }

  function position(container, img, picture) {
    const g = geometry(container, img, picture);
    if (!g) return;
    img.style.width = img.naturalWidth * g.scale + 'px';
    img.style.height = img.naturalHeight * g.scale + 'px';
    img.style.left = g.width / 2 + (.5 - picture.x) * g.dx + 'px';
    img.style.top = g.height / 2 + (.5 - picture.y) * g.dy + 'px';
    img.style.transform = 'translate(-50%, -50%) rotate(' + picture.rotation + 'deg)';
  }

  function paint(container, skin) {
    container.style.setProperty('--appearance-brightness', skin.brightness / 100);
    container.style.setProperty('--appearance-shade', skin.shade / 100);
    container.style.setProperty('--appearance-blur', skin.blur + 'px');
    container.dataset.material = skin.material;
  }

  function luminance(hex) {
    const channels = hex.slice(1).match(/../g).map(part => {
      const n = parseInt(part, 16) / 255;
      return n <= .04045 ? n / 12.92 : ((n + .055) / 1.055) ** 2.4;
    });
    return .2126 * channels[0] + .7152 * channels[1] + .0722 * channels[2];
  }

  function applyAccent(skin, theme) {
    for (const prop of ['--appearance-accent', '--appearance-accent-text', '--appearance-focus']) root.style.removeProperty(prop);
    if (!skin || plain.matches) return;
    const value = luminance(skin.accent);
    const base = luminance(theme === 'dark' ? '#1c2420' : '#ffffff');
    const ratio = (Math.max(value, base) + .05) / (Math.min(value, base) + .05);
    root.style.setProperty('--appearance-accent', skin.accent);
    root.style.setProperty('--appearance-accent-text', 1.05 / (value + .05) >= 4.5 ? '#ffffff' : '#000000');
    root.style.setProperty('--appearance-focus', ratio >= 3 ? skin.accent : theme === 'dark' ? '#75c4a4' : '#24664e');
  }

  function imageSource(asset, pending) {
    if (pending && pending[asset]) return Promise.resolve(pending[asset]);
    if (!cache.has(asset)) {
      if (cache.size >= 4) cache.delete(cache.keys().next().value);
      cache.set(asset, GetAppearanceImage(asset).catch(err => { cache.delete(asset); throw err; }));
    }
    return cache.get(asset);
  }

  async function apply() {
    const revision = ++windowRevision;
    const theme = effective(state.mode);
    root.dataset.theme = theme;
    root.dataset.palette = state.palette || '';
    if (frameTheme !== theme && typeof SetAppearanceFrame === 'function') {
      frameTheme = theme;
      SetAppearanceFrame(theme === 'dark').catch(() => {});
    }
    const skin = skinEditorEnabled ? state.skins.find(s => s.id === state.active) : null;
    applyAccent(skin, theme);
    const picture = choosePicture(skin, theme);
    if (!picture || plain.matches) {
      shownPicture = null;
      delete root.dataset.wallpaper;
      delete root.dataset.material;
      wallpaper.removeAttribute('src');
      return;
    }
    try {
      const url = await imageSource(picture.asset);
      if (revision !== windowRevision) return;
      if (wallpaper.getAttribute('src') !== url) {
        delete root.dataset.wallpaper;
        wallpaper.src = url;
      }
      await wallpaper.decode();
      if (revision !== windowRevision) return;
      paint(stage, skin);
      root.style.setProperty('--appearance-blur', skin.blur + 'px');
      root.dataset.material = skin.material;
      shownPicture = picture;
      position(stage, wallpaper, picture);
      root.dataset.wallpaper = 'true';
    } catch (err) {
      if (revision !== windowRevision) return;
      shownPicture = null;
      delete root.dataset.wallpaper;
      delete root.dataset.material;
      applyAccent(null, theme);
      byId('status').textContent = '皮肤图片无法读取，可在编辑中重新选择。';
    }
  }

  function syncSettings() {
    for (const option of themeOptions) {
      const selected = option.dataset.themeMode === state.mode && (option.dataset.themePalette || '') === (state.palette || '');
      option.setAttribute('aria-pressed', String(selected));
      option.setAttribute('aria-disabled', String(busy));
    }
    if (!skinEditorEnabled) return;
    byId('skin').replaceChildren(new Option('经典', ''), ...state.skins.map(s => new Option(s.name, s.id)));
    byId('skin').value = state.active;
    byId('skin').disabled = byId('add').disabled = busy;
    byId('edit').disabled = busy || !state.active;
  }

  async function save(next, images, status) {
    if (busy) return false;
    busy = true;
    syncSettings();
    editorButtons();
    status.textContent = '';
    try {
      const data = Object.fromEntries(Object.entries(images || {}).map(([key, url]) => [key, url.split(',')[1]]));
      await SaveAppearance(next, data);
      state = next;
      await apply();
      return true;
    } catch (err) {
      status.textContent = '无法保存外观：' + (err.message || err);
      return false;
    } finally {
      busy = false;
      syncSettings();
      editorButtons();
    }
  }

  const slot = () => byId('slot').value;

  function editorButtons() {
    if (!draft) return;
    dialog.querySelector('.appearance-editor-body').inert = busy;
    byId('file').disabled = busy || importing;
    byId('save').disabled = busy || importing;
    byId('close').disabled = busy;
    byId('copy').disabled = busy || importing || !state.skins.some(s => s.id === draft.id) || state.skins.length >= 12;
    byId('delete').hidden = !state.skins.some(s => s.id === draft.id);
    byId('delete').disabled = busy || importing;
    byId('remove-image').disabled = busy || importing || !draft[slot()].asset;
  }

  function openEditor(skin) {
    if (!skin && state.skins.length >= 12) {
      byId('status').textContent = '已保存 12 套皮肤，可先删除一套再新建。';
      return;
    }
    draft = skin ? clone(skin) : {id: makeID(), name: '我的皮肤', light: blankPicture(), dark: blankPicture(), material: 'translucent', brightness: 100, shade: 18, blur: 14, accent: '#43a884'};
    uploads = {};
    byId('slot').value = effective(state.mode);
    byId('scene').value = 'devices';
    byId('wide').setAttribute('aria-pressed', 'false');
    preview.classList.remove('wide');
    byId('editor-status').textContent = '';
    dialog.showModal();
    updateEditor();
    byId('name').focus();
  }

  function showValues() {
    byId('zoom-value').textContent = byId('zoom').value + '%';
    byId('brightness-value').textContent = byId('brightness').value + '%';
    byId('shade-value').textContent = byId('shade').value + '%';
    byId('blur-value').textContent = byId('blur').value + ' px';
    byId('blur-row').hidden = byId('material').value !== 'glass';
  }

  function updateEditor() {
    const picture = draft[slot()];
    byId('name').value = draft.name;
    byId('fit').value = picture.fit;
    byId('zoom').value = Math.round(picture.zoom * 100);
    for (const key of ['material', 'accent', 'brightness', 'shade', 'blur']) byId(key).value = draft[key];
    showValues();
    editorButtons();
    renderPreview();
  }

  async function renderPreview() {
    if (!draft) return;
    const rev = ++previewRevision;
    const theme = slot(), scene = byId('scene').value;
    preview.dataset.previewTheme = theme;
    paint(preview, draft);
    preview.style.setProperty('--appearance-accent', draft.accent);
    const panels = {
      devices: '<div class="appearance-demo-card"><b>REDMI K80</b><span class="bat bat-charging bat-fast bat-paused appearance-demo-battery">84%<span class="bat-detail"><svg class="bat-bolt" viewBox="0 0 24 24"><path d="M16 1 4 12h6l-4 5h5l-3 6 12-11h-6l4-5h-5Z"/></svg><span class="bat-watts">67W</span></span></span><small>无线调试</small></div><div class="appearance-demo-card"><b>Xiaomi Pad 8 Pro</b><small>已连接</small></div>',
      apps: '<div class="appearance-demo-card"><b>应用窗口</b><small>搜索应用…</small><div class="appearance-demo-apps"><span>微信</span><span>相册</span><span>设置</span></div></div>',
      settings: '<div class="appearance-demo-card"><b>设置</b><small>窗口与显示</small><small>开机自启　　关闭</small><small>关闭时最小化到托盘</small></div>',
      crop: ''
    };
    const content = byId('preview-content');
    if (content.dataset.scene !== scene) {
      content.dataset.scene = scene;
      content.innerHTML = panels[scene];
    }
    const picture = scene === 'crop' ? draft[theme] : choosePicture(draft, theme);
    previewPicture = picture;
    if (!picture || !picture.asset) { previewImage.removeAttribute('src'); return; }
    try {
      const url = await imageSource(picture.asset, uploads);
      if (rev !== previewRevision || !draft) return;
      if (previewImage.getAttribute('src') !== url) {
        previewImage.src = url;
        await previewImage.decode();
      }
      if (rev === previewRevision) position(preview, previewImage, picture);
    } catch (err) {
      if (rev === previewRevision) {
        previewImage.removeAttribute('src');
        byId('editor-status').textContent = '图片无法读取，请重新选择。';
      }
    }
  }

  function imageDimensions(bytes) {
    const v = new DataView(bytes);
    if (v.byteLength < 30) throw new Error('图片文件不完整');
    const u = n => v.getUint8(n);
    if (v.getUint32(0) === 0x89504e47 && v.getUint32(12) === 0x49484452) return [v.getUint32(16), v.getUint32(20), 'png'];
    if (v.getUint32(0) === 0x52494646 && v.getUint32(8) === 0x57454250) {
      const type = v.getUint32(12);
      if (type === 0x56503858) {
        if (u(20) & 2) throw new Error('请选择静态 WebP 图片');
        const n = offset => 1 + u(offset) + (u(offset + 1) << 8) + (u(offset + 2) << 16);
        return [n(24), n(27), 'webp'];
      }
      if (type === 0x5650384c && u(20) === 0x2f) {
        const n = v.getUint32(21, true);
        return [(n & 0x3fff) + 1, ((n >>> 14) & 0x3fff) + 1, 'webp'];
      }
      if (type === 0x56503820 && u(23) === 0x9d && u(24) === 1 && u(25) === 0x2a) return [v.getUint16(26, true) & 0x3fff, v.getUint16(28, true) & 0x3fff, 'webp'];
    }
    if (v.getUint16(0) === 0xffd8) {
      for (let i = 2; i + 8 < v.byteLength && u(i++) === 255;) {
        while (i < v.byteLength && u(i) === 255) i++;
        if (i + 7 >= v.byteLength) break;
        const marker = u(i++), length = v.getUint16(i);
        if (marker === 0xda || length < 2 || i + length > v.byteLength) break;
        if ([192, 193, 194, 195, 197, 198, 199, 201, 202, 203, 205, 206, 207].includes(marker)) return [v.getUint16(i + 5), v.getUint16(i + 3), 'jpeg'];
        i += length;
      }
    }
    throw new Error('请选择 JPG、PNG 或静态 WebP 图片');
  }

  async function normalizeImage(file) {
    if (file.size > 25 * 1024 * 1024) throw new Error('图片超过 25 MB');
    const [width, height, format] = imageDimensions(await file.arrayBuffer());
    if (!width || !height || width * height > 40000000 || Math.max(width, height) > 16000) throw new Error('图片尺寸过大，最多 4000 万像素');
    const bitmap = await createImageBitmap(file, {imageOrientation: 'from-image'});
    try {
      const canvas = document.createElement('canvas');
      const mime = format === 'jpeg' ? 'image/jpeg' : 'image/png';
      for (let limit = 2560; limit >= 640; limit = Math.floor(limit * .72)) {
        const scale = Math.min(1, limit / Math.max(bitmap.width, bitmap.height));
        canvas.width = Math.max(1, Math.round(bitmap.width * scale));
        canvas.height = Math.max(1, Math.round(bitmap.height * scale));
        canvas.getContext('2d').drawImage(bitmap, 0, 0, canvas.width, canvas.height);
        const data = canvas.toDataURL(mime, .88);
        if (data.length > 10 && data.split(',')[1].length <= Math.floor(2 * 1024 * 1024 / 3) * 4) return data;
      }
      throw new Error('图片压缩后仍超过 2 MB');
    } finally { bitmap.close(); }
  }

  async function importImage(file) {
    if (!file || !draft || busy) return;
    const selected = slot(), rev = ++importRevision;
    importing = true;
    byId('editor-status').textContent = '正在读取图片…';
    editorButtons();
    try {
      const data = await normalizeImage(file);
      if (!draft || rev !== importRevision) return;
      const id = makeID();
      delete uploads[draft[selected].asset];
      uploads[id] = data;
      draft[selected] = {...blankPicture(), asset: id};
      byId('editor-status').textContent = '';
      updateEditor();
    } catch (err) {
      if (rev === importRevision) byId('editor-status').textContent = err.message || '图片读取失败';
    } finally {
      if (rev === importRevision) { importing = false; editorButtons(); }
    }
  }

  function isOutsideDialog(el, e) {
    if (e.target !== el) return false;
    const rect = el.getBoundingClientRect();
    return e.clientX < rect.left || e.clientX > rect.right || e.clientY < rect.top || e.clientY > rect.bottom;
  }

  let panelDownInside = false;
  byId('open').addEventListener('click', () => {
    panelDownInside = false;
    panel.showModal();
    panel.querySelector('[data-theme-mode][aria-pressed="true"]')?.focus();
  });
  byId('panel-close').addEventListener('click', () => panel.close());
  panel.addEventListener('pointerdown', e => {
    panelDownInside = !isOutsideDialog(panel, e);
  });
  panel.addEventListener('click', e => {
    const outside = isOutsideDialog(panel, e);
    const startedInside = panelDownInside;
    panelDownInside = false;
    if (outside && !startedInside) panel.close();
  });
  panel.addEventListener('close', () => { panelDownInside = false; });
  for (const option of themeOptions) {
    option.addEventListener('click', () => {
      if (option.getAttribute('aria-pressed') === 'true') return;
      const {themeMode: mode, themePalette: palette = ''} = option.dataset;
      save({...state, mode, palette}, null, byId('status'));
    });
  }
  if (skinEditorEnabled) {
    byId('skin-tools').hidden = false;
    byId('skin').addEventListener('change', e => save({...state, active: e.target.value}, null, byId('status')));
    byId('add').addEventListener('click', () => openEditor());
    byId('edit').addEventListener('click', () => openEditor(state.skins.find(s => s.id === state.active)));
  }
  byId('close').addEventListener('click', () => dialog.close());
  dialog.addEventListener('cancel', e => { if (busy) e.preventDefault(); });
  dialog.addEventListener('close', () => { markClosed(); });
  function markClosed() {
    ++importRevision;
    ++previewRevision;
    draft = uploads = drag = null;
    importing = false;
    previewPicture = null;
    previewImage.removeAttribute('src');
  }
  byId('name').addEventListener('input', e => { draft.name = e.target.value; });
  byId('slot').addEventListener('change', updateEditor);
  byId('scene').addEventListener('change', renderPreview);
  byId('wide').addEventListener('click', e => e.currentTarget.setAttribute('aria-pressed', String(preview.classList.toggle('wide'))));
  byId('file').addEventListener('change', e => { importImage(e.target.files[0]); e.target.value = ''; });
  preview.addEventListener('dragover', e => e.preventDefault());
  preview.addEventListener('drop', e => { e.preventDefault(); importImage(e.dataTransfer.files[0]); });
  byId('remove-image').addEventListener('click', () => {
    delete uploads[draft[slot()].asset];
    draft[slot()] = blankPicture();
    updateEditor();
  });
  byId('fit').addEventListener('change', e => { draft[slot()].fit = e.target.value; renderPreview(); });
  byId('zoom').addEventListener('input', e => { draft[slot()].zoom = Number(e.target.value) / 100; showValues(); renderPreview(); });
  byId('rotate').addEventListener('click', () => { const p = draft[slot()]; p.rotation = (p.rotation + 90) % 360; renderPreview(); });
  byId('center').addEventListener('click', () => { draft[slot()].x = draft[slot()].y = .5; renderPreview(); });
  for (const key of ['material', 'accent', 'brightness', 'shade', 'blur']) {
    byId(key).addEventListener('input', e => {
      draft[key] = e.target.type === 'range' ? Number(e.target.value) : e.target.value;
      showValues();
      renderPreview();
    });
  }
  preview.addEventListener('pointerdown', e => {
    const p = draft[slot()];
    if (e.button !== 0 || !p.asset || p !== previewPicture) return;
    drag = {id: e.pointerId, x: e.clientX, y: e.clientY, picture: p};
    preview.setPointerCapture(e.pointerId);
  });
  preview.addEventListener('pointermove', e => {
    if (!drag || drag.id !== e.pointerId) return;
    const p = drag.picture, g = geometry(preview, previewImage, p);
    if (!g) return;
    if (g.dx) p.x = clamp(p.x - (e.clientX - drag.x) / g.dx, 0, 1);
    if (g.dy) p.y = clamp(p.y - (e.clientY - drag.y) / g.dy, 0, 1);
    drag.x = e.clientX; drag.y = e.clientY;
    position(preview, previewImage, p);
  });
  preview.addEventListener('lostpointercapture', () => { drag = null; });
  preview.addEventListener('keydown', e => {
    const offset = {ArrowLeft:[1,0], ArrowRight:[-1,0], ArrowUp:[0,1], ArrowDown:[0,-1]}[e.key];
    const p = draft[slot()];
    if (!offset || !p.asset || p !== previewPicture) return;
    e.preventDefault();
    p.x = clamp(p.x + offset[0] * .03, 0, 1);
    p.y = clamp(p.y + offset[1] * .03, 0, 1);
    position(preview, previewImage, p);
  });

  byId('save').addEventListener('click', async () => {
    draft.name = draft.name.trim();
    if (!draft.name) { byId('editor-status').textContent = '请输入皮肤名称。'; byId('name').focus(); return; }
    const next = clone(state);
    const index = next.skins.findIndex(s => s.id === draft.id);
    if (index < 0) next.skins.push(clone(draft)); else next.skins[index] = clone(draft);
    next.active = draft.id;
    const data = {};
    for (const p of [draft.light, draft.dark]) if (uploads[p.asset]) data[p.asset] = uploads[p.asset];
    if (await save(next, data, byId('editor-status'))) dialog.close();
  });
  byId('copy').addEventListener('click', () => {
    draft.id = makeID();
    draft.name = Array.from(draft.name).slice(0, 29).join('') + ' 副本';
    updateEditor();
  });
  byId('delete').addEventListener('click', async () => {
    if (!confirm('删除这套皮肤并恢复经典外观？')) return;
    const next = {...state, active: '', skins: state.skins.filter(s => s.id !== draft.id)};
    if (await save(next, null, byId('editor-status'))) dialog.close();
  });

  new ResizeObserver(() => position(stage, wallpaper, shownPicture)).observe(stage);
  new ResizeObserver(() => position(preview, previewImage, previewPicture)).observe(preview);
  system.addEventListener('change', () => { if (state.mode === 'system') apply(); });
  plain.addEventListener('change', apply);
  syncSettings();
  apply();
})();
