package novnc

// panelNoVNCChrome is injected into proxied vnc.html so the desktop fills the
// browser, windows stay reachable, and the canvas is rendered with extra pixels.
const panelNoVNCChrome = `
<style id="cws-novnc-hd">
  html, body {
    width: 100%;
    height: 100%;
    margin: 0;
    overflow: hidden;
    background: #000 !important;
    background-image: none !important;
  }
  #noVNC_container,
  #noVNC_container > div,
  #noVNC_transition {
    width: 100% !important;
    height: 100% !important;
    overflow: hidden !important;
    border-radius: 0 !important;
  }
  #noVNC_transition {
    inset: 0 !important;
    background: #000 !important;
  }
  #noVNC_container canvas {
    image-rendering: auto;
    image-rendering: smooth;
  }
</style>
<script id="cws-novnc-hd-script" type="module">
import UI from "./app/ui.js";
(function () {
  if (window.__cwsNoVNCHD) return;
  window.__cwsNoVNCHD = true;

  function pixelRatio() {
    var raw = window.devicePixelRatio || 1;
    // 1x screens still get a light supersample so text stays smooth after fit.
    return Math.min(2, Math.max(raw, 1.5));
  }

  function even(n) {
    n = Math.round(n);
    if (n < 2) return 2;
    return n % 2 === 0 ? n : n - 1;
  }

  var hdReady = false;

  function physicalSize(cssW, cssH) {
    var scale = hdReady ? pixelRatio() : 1;
    var w = even(cssW * scale);
    var h = even(cssH * scale);
    var maxW = 3840;
    var maxH = 2160;
    if (w > maxW || h > maxH) {
      var fit = Math.min(maxW / w, maxH / h);
      w = even(w * fit);
      h = even(h * fit);
      scale = cssW > 0 ? w / cssW : scale;
    }
    if (w < 640) w = 640;
    if (h < 480) h = 480;
    var dpi = Math.round(96 * (cssW > 0 ? w / cssW : scale));
    if (dpi < 96) dpi = 96;
    if (dpi > 192) dpi = 192;
    return { w: w, h: h, dpi: dpi, scale: dpi / 96 };
  }

  function displayURL() {
    var path = location.pathname.replace(/\/vnc(?:_lite)?\.html$/, "/display");
    if (path === location.pathname) path = "/novnc/display";
    return path + location.search;
  }

  var lastTune = "";
  function tuneDesktop(phys) {
    var key = phys.w + "x" + phys.h + "@" + phys.dpi;
    if (key === lastTune) return;
    lastTune = key;
    try {
      fetch(displayURL(), {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          width: phys.w,
          height: phys.h,
          dpi: phys.dpi,
          scale: phys.scale
        })
      }).then(function (res) {
        if (res && res.ok && !hdReady) {
          hdReady = true;
          lastTune = "";
          if (window.UI && UI.rfb) UI.rfb._requestRemoteResize();
        }
      }).catch(function () {});
    } catch (e) {}
  }

  function hookRFB(rfb) {
    if (!rfb || rfb.__cwsHD) return;
    rfb.__cwsHD = true;
    rfb.scaleViewport = true;
    rfb.resizeSession = true;
    rfb.clipViewport = false;
    rfb.qualityLevel = 9;
    rfb.compressionLevel = 0;

    var pending = false;
    var last = 0;
    rfb._requestRemoteResize = function () {
      if (this._viewOnly || !this._supportsSetDesktopSize) {
        this._updateScale && this._updateScale();
        return;
      }
      if (pending) return;
      var now = Date.now();
      if (now - last < 120) {
        clearTimeout(this._cwsResizeTimer);
        var self = this;
        this._cwsResizeTimer = setTimeout(function () { self._requestRemoteResize(); }, 120 - (now - last));
        return;
      }
      var box = this._screen.getBoundingClientRect();
      if (box.width < 32 || box.height < 32) return;
      var phys = physicalSize(box.width, box.height);
      this.scaleViewport = true;
      this._updateScale && this._updateScale();
      if (phys.w === this._fbWidth && phys.h === this._fbHeight) {
        tuneDesktop(phys);
        return;
      }
      pending = true;
      last = now;
      this._pendingRemoteResize = true;
      this._lastResize = now;
      try {
        var messages = (this.constructor && this.constructor.messages) || null;
        if (!messages || !messages.setDesktopSize) throw new Error("setDesktopSize unavailable");
        messages.setDesktopSize(
          this._sock, phys.w, phys.h, this._screenID, this._screenFlags
        );
      } catch (e) {
        pending = false;
        this._pendingRemoteResize = false;
      }
      tuneDesktop(phys);
      var self = this;
      setTimeout(function () {
        pending = false;
        self._pendingRemoteResize = false;
        self._updateScale && self._updateScale();
      }, 400);
    };

    rfb.addEventListener("connect", function () {
      rfb.scaleViewport = true;
      rfb.resizeSession = true;
      // One delayed resize. Repeated SetDesktopSize calls crashed TigerVNC.
      setTimeout(function () {
        rfb.scaleViewport = true;
        rfb.resizeSession = true;
        rfb._requestRemoteResize();
      }, 700);
    });
    window.addEventListener("resize", function () {
      rfb._requestRemoteResize();
    });
  }

  if (UI && typeof UI.applyResizeMode === "function" && !UI.__cwsHDResize) {
    UI.__cwsHDResize = true;
    var apply = UI.applyResizeMode.bind(UI);
    UI.applyResizeMode = function () {
      apply();
      if (UI.rfb) {
        UI.rfb.scaleViewport = true;
        UI.rfb.resizeSession = true;
        UI.rfb.clipViewport = false;
      }
    };
  }

  var tries = 0;
  (function poll() {
    if (UI && UI.rfb) {
      hookRFB(UI.rfb);
      UI.rfb.scaleViewport = true;
      UI.rfb.resizeSession = true;
      UI.rfb._updateScale && UI.rfb._updateScale();
      return;
    }
    tries += 1;
    if (tries < 80) setTimeout(poll, 150);
  })();
})();
</script>
`
