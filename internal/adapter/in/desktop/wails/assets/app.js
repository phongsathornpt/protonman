// Minimal JS island for Wails v3.1 + HTMX v4 (no framework, zero client store).
(function () {
  "use strict";

  var lastPopoverTrigger = null;
  var lastModalTrigger = null;
  var modalWasOpen = false;
  var pendingSidebarFocus = false;
  var pendingSearchToggleFocus = false;
  var pendingMenuFocus = false;
  var lastSessionID = "";
  var lastTermID = "";
  var openToolIDs = new Set();
  var loadEarlierState = null;
  var systemSchemeQuery = window.matchMedia ? window.matchMedia("(prefers-color-scheme: dark)") : null;
  var selectedTheme = document.documentElement.getAttribute("data-theme") || "mocha";

  function applyTheme(theme) {
    selectedTheme = String(theme || "mocha");
    if (selectedTheme === "system") {
      var isDark = !systemSchemeQuery || systemSchemeQuery.matches;
      document.documentElement.setAttribute("data-theme", isDark ? "mocha" : "latte");
    } else {
      document.documentElement.setAttribute("data-theme", selectedTheme);
    }
  }
  applyTheme(selectedTheme);
  if (systemSchemeQuery && typeof systemSchemeQuery.addEventListener === "function") {
    systemSchemeQuery.addEventListener("change", function () {
      if (selectedTheme === "system") applyTheme("system");
    });
  }

  document.addEventListener("keydown", function (e) {
    // Terminal Ctrl+C sends SIGINT (\x03) without clearing the session.
    if (e.target && e.target.classList && e.target.classList.contains("term-prompt-input") && e.ctrlKey && e.key.toLowerCase() === "c") {
      e.preventDefault();
      var form = e.target.closest("form");
      var idInp = form && form.querySelector("input[name='id']");
      if (idInp && window.htmx && typeof window.htmx.ajax === "function") {
        window.htmx.ajax("POST", "/actions/terminal/input", { values: { id: idInp.value, signal: "sigint" }, swap: "none" });
      }
      return;
    }
    // Thai/CJK IME-safe Enter submit (Shift+Enter inserts newline).
    if (e.target && e.target.id === "composerInput" && e.key === "Enter" && !e.shiftKey && !e.metaKey && !e.ctrlKey) {
      if (e.isComposing || e.keyCode === 229) return;
      e.preventDefault();
      var form = document.getElementById("composerForm");
      if (form && e.target.value.trim() !== "") {
        if (typeof form.requestSubmit === "function") {
          form.requestSubmit();
        } else {
          form.dispatchEvent(new Event("submit", { cancelable: true, bubbles: true }));
        }
      }
      return;
    }
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      if (window.htmx && typeof window.htmx.ajax === "function") {
        window.htmx.ajax("POST", "/actions/search/toggle", { swap: "none" });
      } else {
        var searchBtn = document.getElementById("btnSearchToggle");
        if (searchBtn) searchBtn.click();
      }
      return;
    }
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "b") {
      e.preventDefault();
      var sbToggle = document.getElementById("btnSidebarExpand") || document.getElementById("btnSidebarToggle");
      if (sbToggle) {
        pendingSidebarFocus = true;
        sbToggle.click();
      }
      return;
    }
    // Keep keyboard Tab trapped inside an open modal dialog.
    if (e.key === "Tab") {
      var modalCard = document.querySelector(".modal-scrim .modal-card");
      if (modalCard) {
        var focusables = Array.prototype.slice.call(modalCard.querySelectorAll(
          "a[href], button:not([disabled]), input:not([disabled]):not([type='hidden']), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex='-1'])"
        )).filter(function (el) {
          return el.offsetParent !== null || el.classList.contains("sr-only");
        });
        if (focusables.length > 0) {
          var first = focusables[0];
          var last = focusables[focusables.length - 1];
          if (e.shiftKey && (document.activeElement === first || !modalCard.contains(document.activeElement))) {
            e.preventDefault();
            last.focus();
          } else if (!e.shiftKey && (document.activeElement === last || !modalCard.contains(document.activeElement))) {
            e.preventDefault();
            first.focus();
          }
        }
      }
      return;
    }
    // Arrow-key navigation inside open popover menus (Host switcher, Filter, Session actions).
    var activeMenu = document.querySelector("[role='menu']");
    if (activeMenu && (e.key === "ArrowDown" || e.key === "ArrowUp" || e.key === "Home" || e.key === "End")) {
      var items = Array.prototype.slice.call(activeMenu.querySelectorAll("[role='menuitem'], [role='menuitemradio']"));
      if (items.length > 0) {
        e.preventDefault();
        var curIdx = items.indexOf(document.activeElement);
        var nextIdx = 0;
        if (e.key === "ArrowDown") {
          nextIdx = curIdx >= 0 ? (curIdx + 1) % items.length : 0;
        } else if (e.key === "ArrowUp") {
          nextIdx = curIdx > 0 ? curIdx - 1 : items.length - 1;
        } else if (e.key === "End") {
          nextIdx = items.length - 1;
        }
        items[nextIdx].focus();
        return;
      }
    }
    if (e.key === "Escape") {
      var cancelRename = document.getElementById("btnCancelRename");
      if (cancelRename) {
        cancelRename.click();
        return;
      }
      var imgEl = document.getElementById("lightboxImage");
      if (imgEl) imgEl.removeAttribute("src");
      var detailBack = document.getElementById("btnDetailBack");
      if (detailBack) {
        detailBack.click();
        return;
      }
      var modalBackdrop = document.getElementById("modalBackdrop");
      if (modalBackdrop) {
        modalBackdrop.click();
        return;
      }
      var backdrop = document.getElementById("popoverBackdrop");
      if (backdrop) {
        backdrop.click();
        var trigger = (lastPopoverTrigger && document.contains(lastPopoverTrigger)) ? lastPopoverTrigger : document.getElementById("btnHostTrigger");
        if (trigger) trigger.focus();
        lastPopoverTrigger = null;
        return;
      }
      var closeSearch = document.getElementById("btnCloseSearch");
      if (closeSearch) {
        closeSearch.click();
        var sb = document.getElementById("btnSearchToggle");
        if (sb) sb.focus();
        return;
      }
      var permDeny = !isEditable(e.target) && document.querySelector("[data-perm-action='deny']");
      if (permDeny) {
        permDeny.click();
      }
    }
    if (e.key === "Enter" && !e.shiftKey && !e.metaKey && !e.ctrlKey && !e.altKey) {
      if (!isEditable(e.target) &&
          !document.getElementById("modalBackdrop") &&
          !document.getElementById("popoverBackdrop") &&
          !document.getElementById("btnCloseSearch")) {
        var permAllow = document.querySelector("[data-perm-action='allow']");
        if (permAllow) {
          e.preventDefault();
          permAllow.click();
        }
      }
    }
  });

  function isEditable(el) {
    if (!el || !el.tagName) return false;
    var tag = el.tagName.toUpperCase();
    return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el.isContentEditable;
  }

  function updateTimelineFade() {
    var tl = document.getElementById("timeline");
    var fade = document.getElementById("tlFade");
    var jump = document.getElementById("jumpToBottom");
    if (!tl || !fade || !jump) return;
    var atBottom = tl.scrollHeight - tl.scrollTop - tl.clientHeight < 24;
    fade.hidden = atBottom;
    jump.hidden = atBottom;
  }

  // Lightweight sidebar splitter (200px - 380px, viewport-clamped, persisted via localStorage).
  var SIDEBAR_DEFAULT_W = 244;
  var SIDEBAR_STORAGE_KEY = "protonman.sidebar.width";

  function clampSidebarWidth(raw) {
    var viewportMax = Math.max(200, Math.min(380, (window.innerWidth || 1280) - 360));
    return Math.round(Math.max(200, Math.min(viewportMax, raw)));
  }

  function applySidebarWidth(raw, persist) {
    var w = clampSidebarWidth(raw);
    document.documentElement.style.setProperty("--sidebar-w", w + "px");
    if (persist) {
      try { window.localStorage.setItem(SIDEBAR_STORAGE_KEY, String(w)); } catch (_) {}
    }
  }

  try {
    var savedW = parseInt(window.localStorage.getItem(SIDEBAR_STORAGE_KEY) || "", 10);
    if (!isNaN(savedW) && savedW >= 200) applySidebarWidth(savedW, false);
  } catch (_) {}

  window.addEventListener("resize", function () {
    var cur = parseInt(document.documentElement.style.getPropertyValue("--sidebar-w") || "", 10);
    if (!isNaN(cur)) applySidebarWidth(cur, false);
  });

  document.addEventListener("mousedown", function (e) {
    if (!e.target || e.target.id !== "sidebarResizer") return;
    e.preventDefault();
    var resizer = e.target;
    resizer.classList.add("dragging");
    document.body.classList.add("is-resizing");
    var moved = false;
    var lastW = SIDEBAR_DEFAULT_W;
    var onMove = function (ev) {
      moved = true;
      lastW = clampSidebarWidth(ev.clientX);
      document.documentElement.style.setProperty("--sidebar-w", lastW + "px");
    };
    var onUp = function () {
      resizer.classList.remove("dragging");
      document.body.classList.remove("is-resizing");
      if (moved) {
        try { window.localStorage.setItem(SIDEBAR_STORAGE_KEY, String(lastW)); } catch (_) {}
      }
      document.removeEventListener("mousemove", onMove);
      document.removeEventListener("mouseup", onUp);
    };
    document.addEventListener("mousemove", onMove);
    document.addEventListener("mouseup", onUp);
  });

  document.addEventListener("dblclick", function (e) {
    if (!e.target || e.target.id !== "sidebarResizer") return;
    document.documentElement.style.removeProperty("--sidebar-w");
    try { window.localStorage.removeItem(SIDEBAR_STORAGE_KEY); } catch (_) {}
  });

  document.addEventListener("input", function (e) {
    if (e.target && e.target.id === "composerInput") {
      e.target.style.height = "auto";
      e.target.style.height = Math.min(160, e.target.scrollHeight) + "px";
    }
  });

  document.addEventListener("toggle", function (e) {
    var det = e.target;
    if (!det || !det.matches || !det.matches("details[data-tool-id]")) return;
    var tid = det.getAttribute("data-tool-id");
    if (!tid) return;
    if (det.open) {
      if (openToolIDs.size >= 100) {
        var first = openToolIDs.values().next().value;
        openToolIDs.delete(first);
      }
      openToolIDs.add(tid);
    } else {
      openToolIDs.delete(tid);
    }
  }, true);

  document.addEventListener("scroll", function (e) {
    if (e.target && e.target.id === "timeline") {
      updateTimelineFade();
    }
  }, true);

  // Drag-and-drop image overlay feedback (native Wails WindowFilesDropped handles actual file paths).
  var dragDepth = 0;
  function setDragOverlay(active) {
    var scope = document.getElementById("session-drop-scope");
    if (scope) scope.classList.toggle("is-drag-over", active);
  }
  document.addEventListener("dragenter", function (e) {
    if (e.dataTransfer && e.dataTransfer.types && Array.prototype.indexOf.call(e.dataTransfer.types, "Files") >= 0) {
      dragDepth++;
      setDragOverlay(true);
    }
  });
  document.addEventListener("dragover", function (e) {
    if (e.dataTransfer && e.dataTransfer.types && Array.prototype.indexOf.call(e.dataTransfer.types, "Files") >= 0) {
      e.preventDefault();
    }
  });
  document.addEventListener("dragleave", function () {
    dragDepth = Math.max(0, dragDepth - 1);
    if (dragDepth === 0) setDragOverlay(false);
  });
  document.addEventListener("drop", function (e) {
    if (e.dataTransfer && e.dataTransfer.types && Array.prototype.indexOf.call(e.dataTransfer.types, "Files") >= 0) {
      e.preventDefault();
    }
    dragDepth = 0;
    setDragOverlay(false);
  });

  window.addEventListener("resize", updateTimelineFade);

  document.addEventListener("click", function (e) {
    var jumpBtn = e.target && e.target.closest ? e.target.closest("#jumpToBottom") : null;
    if (jumpBtn) {
      var tl = document.getElementById("timeline");
      if (tl) tl.scrollTop = tl.scrollHeight;
      updateTimelineFade();
      return;
    }
    // Keep external markdown links from navigating the single Wails WebView away from the app.
    var extLink = e.target && e.target.closest ? e.target.closest(".md-body a[href]") : null;
    if (extLink) {
      var href = extLink.getAttribute("href") || "";
      if (/^https?:\/\//i.test(href)) {
        e.preventDefault();
        if (window.wails && window.wails.Browser && typeof window.wails.Browser.OpenURL === "function") {
          window.wails.Browser.OpenURL(href);
        }
        return;
      }
    }
    var inlineConfirmCancel = e.target && e.target.closest ? e.target.closest("[data-confirm-cancel]") : null;
    if (inlineConfirmCancel) {
      var wrap = inlineConfirmCancel.closest(".confirm-inline-wrap");
      var armBtn = wrap && wrap.querySelector("[data-confirm-inline]");
      if (armBtn) {
        armBtn.dataset.confirmArmed = "";
        var txt = armBtn.querySelector("[data-confirm-text]");
        if (txt) txt.textContent = armBtn.getAttribute("data-confirm-label") || "Delete";
      }
      inlineConfirmCancel.remove();
      return;
    }
    var inlineConfirmBtn = e.target && e.target.closest ? e.target.closest("[data-confirm-inline]") : null;
    if (inlineConfirmBtn) {
      if (inlineConfirmBtn.dataset.confirmArmed !== "true") {
        inlineConfirmBtn.dataset.confirmArmed = "true";
        var labelSpan = inlineConfirmBtn.querySelector("[data-confirm-text]");
        if (labelSpan) labelSpan.textContent = "Confirm";
        var cWrap = inlineConfirmBtn.closest(".confirm-inline-wrap");
        if (cWrap && !cWrap.querySelector("[data-confirm-cancel]")) {
          var cancelBtn = document.createElement("button");
          cancelBtn.type = "button";
          cancelBtn.className = "btn-ref sm";
          cancelBtn.setAttribute("data-confirm-cancel", "true");
          cancelBtn.textContent = "Cancel";
          cWrap.appendChild(cancelBtn);
        }
        return;
      }
      var postURL = inlineConfirmBtn.getAttribute("data-confirm-url") || "";
      var rawVals = inlineConfirmBtn.getAttribute("data-confirm-vals") || "{}";
      var parsedVals = {};
      try { parsedVals = JSON.parse(rawVals); } catch (_) {}
      inlineConfirmBtn.dataset.confirmArmed = "";
      if (postURL && window.htmx && typeof window.htmx.ajax === "function") {
        window.htmx.ajax("POST", postURL, { values: parsedVals, swap: "none" });
      }
      return;
    }
    var sbBtn = e.target && e.target.closest ? e.target.closest("#btnSidebarToggle, #btnSidebarExpand") : null;
    if (sbBtn) {
      pendingSidebarFocus = true;
    }
    var closeSearchBtn = e.target && e.target.closest ? e.target.closest("#btnCloseSearch") : null;
    if (closeSearchBtn) {
      pendingSearchToggleFocus = true;
    }
    // Remember which trigger opened the active popover so Escape returns focus accurately.
    var popTrigger = e.target && e.target.closest ? e.target.closest("#btnHostTrigger, #btnFilterTrigger, .sess-more, [aria-label='Terminal actions']") : null;
    if (popTrigger) {
      lastPopoverTrigger = popTrigger;
      pendingMenuFocus = popTrigger.getAttribute("aria-expanded") !== "true";
    }
    // Release decoded bitmap immediately when closing the image viewer lightbox (memory-first P0).
    if (e.target && e.target.closest && e.target.closest("#btnCloseModal, #modalBackdrop")) {
      var lb = document.getElementById("lightboxImage");
      if (lb) lb.removeAttribute("src");
    }
    // Toggle password visibility for API key / secret fields.
    var eyeBtn = e.target && e.target.closest ? e.target.closest("[data-toggle-secret]") : null;
    if (eyeBtn) {
      var targetId = eyeBtn.getAttribute("data-toggle-secret");
      var secretInp = targetId && document.getElementById(targetId);
      if (secretInp) {
        secretInp.type = secretInp.type === "password" ? "text" : "password";
        eyeBtn.setAttribute("aria-label", secretInp.type === "password" ? "Show API key" : "Hide API key");
      }
      return;
    }
    // Remove a folder row from the Project Settings form and keep primaryIndex contiguous.
    var removeBtn = e.target && e.target.closest ? e.target.closest("[data-remove-row]") : null;
    if (removeBtn) {
      var row = removeBtn.closest("[data-folder-row]");
      var list = row && row.parentElement;
      if (!row || !list) return;
      var rows = list.querySelectorAll("[data-folder-row]");
      if (rows.length <= 1) return;
      row.remove();
      var remaining = list.querySelectorAll("[data-folder-row]");
      var hasPrimary = false;
      remaining.forEach(function (r, idx) {
        var radio = r.querySelector("input[name='primaryIndex']");
        if (radio) {
          radio.value = String(idx);
          if (radio.checked) hasPrimary = true;
        }
        var btn = r.querySelector("[data-remove-row]");
        if (btn) btn.disabled = remaining.length <= 1;
      });
      if (!hasPrimary && remaining.length > 0) {
        var firstRadio = remaining[0].querySelector("input[name='primaryIndex']");
        if (firstRadio) firstRadio.checked = true;
      }
      return;
    }
    var copyTargetBtn = e.target && e.target.closest ? e.target.closest("[data-copy-target]") : null;
    if (copyTargetBtn && navigator.clipboard) {
      var sel = copyTargetBtn.getAttribute("data-copy-target") || "";
      var id = sel.charAt(0) === "#" ? sel.slice(1) : sel;
      var srcEl = id ? document.getElementById(id) : null;
      var targetText = srcEl ? (srcEl.textContent || "") : "";
      navigator.clipboard.writeText(targetText).then(function () {
        copyTargetBtn.classList.add("copied");
        setTimeout(function () { copyTargetBtn.classList.remove("copied"); }, 1200);
      }).catch(function () {});
      return;
    }
    var copyAttrBtn = e.target && e.target.closest ? e.target.closest("[data-copy-text]") : null;
    if (copyAttrBtn && navigator.clipboard) {
      var text = copyAttrBtn.getAttribute("data-copy-text") || "";
      navigator.clipboard.writeText(text).then(function () {
        if (copyAttrBtn.textContent.trim() !== "") {
          var prev = copyAttrBtn.textContent;
          copyAttrBtn.textContent = "Copied";
          setTimeout(function () { copyAttrBtn.textContent = prev; }, 1200);
        } else {
          copyAttrBtn.classList.add("copied");
          setTimeout(function () { copyAttrBtn.classList.remove("copied"); }, 1200);
        }
      }).catch(function () {});
      return;
    }
    var btn = e.target && e.target.closest ? e.target.closest(".code-copy") : null;
    if (!btn) return;
    var card = btn.closest(".code-card");
    var code = card && card.querySelector("code");
    if (!code || !navigator.clipboard) return;
    navigator.clipboard.writeText(code.textContent || "").then(function () {
      var prev = btn.textContent;
      btn.textContent = "Copied";
      setTimeout(function () { btn.textContent = prev; }, 1200);
    }).catch(function () {});
  });

  document.addEventListener("htmx:after:request", function (e) {
    var src = e.detail && e.detail.elt ? e.detail.elt : e.target;
    if (!src) return;
    var status = e.detail && e.detail.ctx && e.detail.ctx.response ? e.detail.ctx.response.status : 200;
    if (status >= 400) return;
    if (src.id === "composerForm") {
      var ta = document.getElementById("composerInput");
      if (ta) {
        ta.value = "";
        ta.style.height = "";
      }
    } else if (src.classList && src.classList.contains("term-input-form")) {
      var inp = src.querySelector(".term-input");
      if (inp) inp.value = "";
    }
  });

  document.addEventListener("htmx:before:request", function (e) {
    var src = e.detail && e.detail.elt ? e.detail.elt : e.target;
    if (src && src.id === "btnLoadEarlier") {
      var tl = document.getElementById("timeline");
      if (tl) {
        loadEarlierState = { height: tl.scrollHeight, top: tl.scrollTop };
      }
    }
  });

  document.addEventListener("htmx:after:swap", function () {
    if (lastPopoverTrigger && !document.contains(lastPopoverTrigger)) {
      lastPopoverTrigger = null;
    }
    var modalNowOpen = !!document.querySelector(".modal-scrim");
    if (modalNowOpen && !modalWasOpen) {
      modalWasOpen = true;
      var activeEl = document.activeElement;
      if (activeEl && !activeEl.closest(".modal-scrim")) {
        lastModalTrigger = activeEl;
      }
      var closeBtn = document.getElementById("btnCloseModal");
      if (closeBtn) closeBtn.focus();
    } else if (!modalNowOpen && modalWasOpen) {
      modalWasOpen = false;
      if (lastModalTrigger && document.contains(lastModalTrigger)) {
        lastModalTrigger.focus();
      }
      lastModalTrigger = null;
    }
    var tl = document.getElementById("timeline");
    if (tl) {
      var inner = tl.querySelector(".tl-inner");
      var sid = inner ? (inner.getAttribute("data-session-id") || "") : "";
      if (sid !== lastSessionID) {
        lastSessionID = sid;
        openToolIDs.clear();
        tl.scrollTop = tl.scrollHeight;
      } else if (loadEarlierState) {
        var delta = tl.scrollHeight - loadEarlierState.height;
        if (delta > 0) tl.scrollTop = loadEarlierState.top + delta;
        loadEarlierState = null;
      } else if (tl.scrollHeight - tl.scrollTop - tl.clientHeight < 88) {
        tl.scrollTop = tl.scrollHeight;
      }
      if (openToolIDs.size > 0) {
        tl.querySelectorAll("details[data-tool-id]").forEach(function (det) {
          if (openToolIDs.has(det.getAttribute("data-tool-id"))) det.open = true;
        });
      }
      updateTimelineFade();
    }
    if (pendingSidebarFocus) {
      var sbEl = document.getElementById("sidebar");
      var isCollapsed = sbEl && sbEl.classList.contains("collapsed");
      var nextSbBtn = document.getElementById(isCollapsed ? "btnSidebarExpand" : "btnSidebarToggle");
      if (nextSbBtn && nextSbBtn.offsetParent !== null) {
        pendingSidebarFocus = false;
        nextSbBtn.focus();
      }
    }
    if (pendingSearchToggleFocus) {
      var srchToggle = document.getElementById("btnSearchToggle");
      if (srchToggle && !document.getElementById("sbSearchInput")) {
        pendingSearchToggleFocus = false;
        srchToggle.focus();
      }
    }
    if (pendingMenuFocus) {
      var menu = document.querySelector("[role='menu']");
      if (menu) {
        pendingMenuFocus = false;
        var initialItem = menu.querySelector(".selected, [role='menuitem'], [role='menuitemradio']");
        if (initialItem) initialItem.focus();
      }
    }
    var inp = document.getElementById("sbSearchInput");
    if (inp && inp.dataset.autofocus === "true") {
      inp.focus();
      inp.dataset.autofocus = "";
    }
    var renameInp = document.getElementById("sessRenameInput");
    if (renameInp && renameInp.dataset.autofocus === "true") {
      renameInp.focus();
      renameInp.select();
      renameInp.dataset.autofocus = "";
    }
    // Keep terminal pinned to bottom only when newly opened/switched or already near the end.
    var term = document.querySelector(".term-screen-full");
    if (term) {
      if (term.id !== lastTermID) {
        lastTermID = term.id;
        term.scrollTop = term.scrollHeight;
      } else if (term.scrollHeight - term.scrollTop - term.clientHeight < 64) {
        term.scrollTop = term.scrollHeight;
      }
    } else {
      lastTermID = "";
    }
  });

  document.body.addEventListener("proton:theme", function (e) {
    var theme = e.detail && (e.detail.value || e.detail);
    if (theme) applyTheme(String(theme));
  });

  function bindWailsEvents() {
    if (window.wails && window.wails.Events && typeof window.wails.Events.On === "function") {
      window.wails.Events.On("proton:refresh", function () {
        document.body.dispatchEvent(new CustomEvent("proton:refresh"));
      });
      return true;
    }
    return false;
  }
  if (!bindWailsEvents()) {
    window.addEventListener("wails:runtime:ready", bindWailsEvents, { once: true });
    document.addEventListener("DOMContentLoaded", bindWailsEvents, { once: true });
  }
  document.addEventListener("DOMContentLoaded", updateTimelineFade, { once: true });
})();
