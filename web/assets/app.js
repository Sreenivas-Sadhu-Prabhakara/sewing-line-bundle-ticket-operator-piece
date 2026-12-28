/* Sewing-line bundle ticket & operator piece-rate — the local interface.
 *
 * Every rule lives in the Go package behind /api. This file reads the answers
 * and draws them; it works nothing out for itself, so there is no second copy
 * of the rounding rule, the idempotence check or the sequence logic to drift
 * out of step with the one that is tested.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * an operator's name, a style name and a correction's reason are whatever
 * somebody typed, and they go into the page as text and never as markup.
 *
 * Every option element this file creates is given an explicit value. An option
 * element with no value submits its own label text, and a placeholder reading
 * "— every line —" arriving at the server as a line name is a bug that has bitten
 * this catalog twice; the server refuses unknown selections as well. */
(function () {
  "use strict";

  /* ---------- small helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) { while (node && node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (key) {
      var value = params[key];
      if (value === undefined || value === null || value === "") return;
      parts.push(encodeURIComponent(key) + "=" + encodeURIComponent(value));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      var type = response.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!response.ok) throw new Error("the tool returned " + response.status);
        return response.text();
      }
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  /* An option always carries its own value. */
  function option(select, value, label) {
    var node = el("option", null, label);
    node.value = value;
    select.appendChild(node);
    return node;
  }

  function fillSelect(select, values, placeholder, keep) {
    var previous = keep === undefined ? select.value : keep;
    clear(select);
    if (placeholder !== null) option(select, "", placeholder);
    values.forEach(function (item) {
      option(select, item.value, item.label);
    });
    if (previous) select.value = previous;
    if (!select.value && select.options.length) select.selectedIndex = 0;
  }

  var state = null;

  function money(minor) {
    if (minor === null || minor === undefined) return "";
    var symbol = (state && state.symbol) || "";
    var negative = minor < 0;
    var v = negative ? -minor : minor;
    var major = Math.floor(v / 100);
    var rest = v % 100;
    return (negative ? "-" : "") + symbol + major + "." + (rest < 10 ? "0" + rest : rest);
  }

  function cell(row, text, className) {
    var td = el("td", className, text);
    row.appendChild(td);
    return td;
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function showTab(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      var panel = byId("panel-" + button.getAttribute("data-tab"));
      if (panel) panel.hidden = !on;
    });
    flash("");
    if (!state) return;
    if (name === "wip") drawWIP();
    if (name === "payout") drawPayout();
    if (name === "gaps") drawGaps();
  }
  tabs.forEach(function (button) {
    button.addEventListener("click", function () { showTab(button.getAttribute("data-tab")); });
  });

  /* ---------- state ---------- */

  function bundleOptions() {
    return (state.bundles || []).map(function (b) {
      return { value: b.ticket, label: b.ticket + " · " + b.pieces + " pcs" };
    });
  }

  function lotOptions() {
    return (state.lots || []).map(function (l) { return { value: l.number, label: l.number + " · " + l.style }; });
  }

  function styleOptions() {
    return (state.styles || []).map(function (s) { return { value: s.code, label: s.code + " · " + s.name }; });
  }

  function lineOptions() {
    return (state.lines || []).map(function (line) { return { value: line, label: line }; });
  }

  function operatorOptions() {
    return (state.operators || []).filter(function (o) { return o.active; }).map(function (o) {
      return { value: o.code, label: o.code + " · " + o.name };
    });
  }

  function refresh() {
    return api("GET", "/api/state").then(function (payload) {
      state = payload;
      draw();
      return payload;
    });
  }

  function draw() {
    byId("data-file").textContent = state.dataFile;
    byId("minor-word").textContent = state.minorName || "paise";

    // The operation list belongs to the ticket in the box, so a refresh after a
    // scan must not wipe it: the next coupon off the same bundle is the common
    // case and retyping the ticket for it would be absurd.
    if (!byId("scan-ticket").value.trim()) {
      fillSelect(byId("scan-op"), [], "— pick a bundle first —");
    }
    fillSelect(byId("scan-operator"), operatorOptions(), "— choose the operator —");
    fillSelect(byId("wip-line"), lineOptions(), "— every line —");
    fillSelect(byId("wip-lot"), lotOptions(), "— every cut lot —");
    fillSelect(byId("wip-style"), styleOptions(), "— every style —");
    fillSelect(byId("payout-line"), lineOptions(), "— every line —");
    fillSelect(byId("gaps-line"), lineOptions(), "— every line —");
    fillSelect(byId("gaps-lot"), lotOptions(), "— every cut lot —");
    fillSelect(byId("lot-style"), styleOptions(), "— choose a style —");
    fillSelect(byId("print-lot"), lotOptions(), "— choose a cut lot —");
    fillSelect(byId("style-load"), styleOptions(), "— start a new style —");
    fillSelect(byId("unit-market"), (state.markets || []).map(function (m) {
      return { value: m.code, label: m.label + " (" + m.minorName + ")" };
    }), "— choose the market —", state.unit.market || "");

    printSizes();

    if (!byId("scan-shift").value) byId("scan-shift").value = state.today;
    if (!byId("payout-shift").value) byId("payout-shift").value = (state.shifts && state.shifts[0]) || state.today;
    if (!byId("lot-cuton").value) byId("lot-cuton").value = state.today;
    if (!byId("style-from").value) byId("style-from").value = state.today;
    byId("unit-name").value = state.unit.name || "";
    byId("unit-hours").value = state.unit.shiftHours || "";
    byId("scan-clock").textContent = "today is " + state.today + " on this machine";

    drawProblems();
    drawOperators();
    drawDataNote();
  }

  function drawProblems() {
    var box = byId("problems");
    clear(box);
    if (!state.problems || !state.problems.length) return;
    var alarm = el("div", "alarm");
    alarm.appendChild(el("h3", null, "This register has problems that must be settled before any sheet is paid"));
    alarm.appendChild(el("p", null, "Every append this tool performs makes these impossible, so they came from outside it — a data file edited by hand, or two copies merged."));
    var list = el("ul");
    state.problems.forEach(function (problem) {
      list.appendChild(el("li", null, problem.what + " — " + problem.detail));
    });
    alarm.appendChild(list);
    box.appendChild(alarm);
  }

  function drawOperators() {
    var body = byId("op-table").querySelector("tbody");
    clear(body);
    (state.operators || []).forEach(function (operator) {
      var row = el("tr");
      cell(row, operator.code, "mono");
      cell(row, operator.name);
      cell(row, operator.line || "—");
      var td = el("td");
      td.appendChild(el("span", "chip " + (operator.active ? "green" : "grey"), operator.active ? "on the line" : "not on the line"));
      row.appendChild(td);
      body.appendChild(row);
    });
    if (!(state.operators || []).length) {
      var empty = el("tr");
      cell(empty, "No operators yet. Nobody can be paid until they are in here.", null).colSpan = 4;
      body.appendChild(empty);
    }
  }

  function drawDataNote() {
    var box = byId("data-note");
    clear(box);
    var p = el("p", "hint");
    p.appendChild(document.createTextNode("Everything is in one file: "));
    p.appendChild(el("code", null, state.dataFile));
    p.appendChild(document.createTextNode(". It holds operator names, their scans and their earnings, is written readable by the user account that runs this tool and by nobody else on the machine, and is never sent anywhere. Back it up the way you back up anything else that matters; copy it and the copy is readable by whoever can read the copy."));
    box.appendChild(p);
    box.appendChild(el("p", "hint", "The register currently holds " + state.entries + " entries across " + (state.bundles || []).length +
      " bundles. Entries are never edited and never deleted — " +
      "earnings are worked out by replaying them every time they are asked for, so there is no stored total that can disagree with them."));
    box.appendChild(el("p", "hint", "Rounding: " + state.rounding));
  }

  /* ---------- scan ---------- */

  function loadOperationsForTicket(ticket, select, onReady) {
    if (!ticket) { fillSelect(select, [], "— pick a bundle first —"); return; }
    api("GET", "/api/bundle" + query({ ticket: ticket })).then(function (payload) {
      fillSelect(select, payload.style.operations.map(function (op) {
        return { value: op.code, label: op.seq + " · " + op.code + " · " + op.name + " · " + op.rate.milliMinor / 1000 + " " + state.minorName + "/pc" };
      }), "— choose the operation —", "");
      if (onReady) onReady(payload);
    }).catch(function (err) {
      fillSelect(select, [], "— this ticket is not in the register —");
      fail(err);
    });
  }

  byId("scan-ticket").addEventListener("change", function () {
    loadOperationsForTicket(byId("scan-ticket").value.trim(), byId("scan-op"), function (payload) {
      var pieces = byId("scan-pieces");
      pieces.max = String(payload.bundle.pieces);
      pieces.placeholder = "whole bundle (" + payload.bundle.pieces + ")";
      flash("Bundle " + payload.bundle.ticket + ": style " + payload.style.code + ", size " + payload.bundle.size + ", " + payload.bundle.pieces + " pieces.", "ok");
    });
  });

  function scanBody() {
    var pieces = byId("scan-pieces").value.trim();
    return {
      ticket: byId("scan-ticket").value.trim(),
      opCode: byId("scan-op").value,
      operator: byId("scan-operator").value,
      pieces: pieces === "" ? 0 : Number(pieces),
      shiftDate: byId("scan-shift").value
    };
  }

  byId("scan-go").addEventListener("click", function () {
    var body = scanBody();
    if (!body.ticket || !body.opCode || !body.operator) {
      fail(new Error("a scan needs a bundle ticket, an operation and an operator"));
      return;
    }
    api("POST", "/api/scan", body).then(function (result) {
      drawScanResult(result);
      flash("");
      byId("scan-pieces").value = "";
      return refresh();
    }).catch(function (err) { clear(byId("scan-result")); fail(err); });
  });

  byId("scan-notdone").addEventListener("click", function () {
    var body = scanBody();
    if (!body.ticket || !body.opCode || !body.operator) {
      fail(new Error("a declaration needs a bundle ticket, an operation, and the card number of whoever is signing it"));
      return;
    }
    var reason = window.prompt("Why was operation " + body.opCode + " not performed on bundle " + body.ticket + "? This is recorded with your card number and shown on every view of the bundle.");
    if (reason === null) return;
    api("POST", "/api/not-done", {
      ticket: body.ticket, opCode: body.opCode, by: body.operator,
      reason: reason, shiftDate: body.shiftDate
    }).then(function (entry) {
      var box = byId("scan-result");
      clear(box);
      var card = el("div", "verdict warn");
      card.appendChild(el("div", "head", "Recorded as declared not done — entry #" + entry.id));
      card.appendChild(el("div", "body", "Operation " + entry.opCode + " on bundle " + entry.ticket + " is now recorded as NOT performed, signed by " + entry.operator + ": " + entry.reason + ". It pays nothing. This is the only thing in this tool that means no work was done; the absence of a scan never does."));
      box.appendChild(card);
      flash("");
      return refresh();
    }).catch(fail);
  });

  function drawScanResult(result) {
    var box = byId("scan-result");
    clear(box);
    var level = result.outcome === "recorded" ? "ok" : (result.outcome === "already-recorded" ? "warn" : "bad");
    var heading = {
      "recorded": "Recorded",
      "already-recorded": "Already recorded — not paid twice",
      "claimed-by-another-operator": "Not paid to you — another operator holds this coupon"
    }[result.outcome] || result.outcome;

    var card = el("div", "verdict " + level);
    card.appendChild(el("div", "head", heading));
    card.appendChild(el("div", "body", result.message));
    card.appendChild(el("div", "amount", money(result.amountMinor)));
    var pays = result.pays;
    card.appendChild(el("div", "body",
      "Entry #" + pays.id + " · " + pays.ticket + " · operation " + pays.opCode +
      " · " + pays.pieces + " pieces · rate " + (pays.rate.milliMinor / 1000) + " " + state.minorName +
      "/pc effective " + pays.rate.from + " (" + (pays.rate.note || "no rate sheet reference") + ")" +
      " · shift " + pays.shiftDate + " · recorded " + pays.recordedAt));
    box.appendChild(card);
    if (result.flags && result.flags.length) box.appendChild(drawFlags(result.flags));
  }

  function drawFlags(flags) {
    var list = el("ul", "flags");
    flags.forEach(function (flag) {
      var item = el("li", flag.kind === "bundle-cannot-be-read" || flag.kind === "finished-with-gap" ? "bad" : null);
      item.appendChild(el("span", "k", flag.kind + (flag.opCode ? " · " + flag.opCode : "") + (flag.ticket ? " · " + flag.ticket : "")));
      item.appendChild(document.createTextNode(flag.detail));
      if (flag.rule) item.appendChild(el("span", "rule", flag.rule));
      list.appendChild(item);
    });
    return list;
  }

  /* ---------- bundle ---------- */

  function showBundle(ticket) {
    var box = byId("bundle-out");
    api("GET", "/api/bundle" + query({ ticket: ticket })).then(function (payload) {
      clear(box);
      var head = el("p", "who", "Cut lot " + payload.lot.number + " · style " + payload.style.code + " (" + payload.style.name + ") · size " +
        payload.bundle.size + " · bundle " + payload.bundle.number + " · " + payload.bundle.pieces + " pieces · line " + (payload.bundle.line || "not allocated"));
      box.appendChild(head);

      var table = el("table", "breakdown board");
      var thead = el("thead");
      var hrow = el("tr");
      ["Seq", "Op", "Operation", "Rate/pc", "State", "What that means"].forEach(function (h) { hrow.appendChild(el("th", null, h)); });
      thead.appendChild(hrow);
      table.appendChild(thead);
      var body = el("tbody");
      payload.operations.forEach(function (op) {
        var row = el("tr");
        cell(row, op.seq, "num");
        cell(row, op.code, "mono");
        cell(row, op.name);
        cell(row, op.rateText, "num");
        var td = el("td");
        var chipClass = op.state === "recorded" ? "green" : (op.state === "declared-not-done" ? "grey" : "amber");
        td.appendChild(el("span", "chip " + chipClass, op.state));
        if (op.entry) td.appendChild(el("span", "sub2", "entry #" + op.entry.id + " · " + op.entry.operator + (op.entry.reason ? " · " + op.entry.reason : "")));
        row.appendChild(td);
        cell(row, op.meaning, op.state === "not-recorded" ? "unknown" : null);
        body.appendChild(row);
      });
      table.appendChild(body);
      var wrap = el("div", "tablewrap");
      wrap.appendChild(table);
      box.appendChild(wrap);

      if (payload.flags && payload.flags.length) box.appendChild(drawFlags(payload.flags));
      else box.appendChild(el("p", "hint", "No sequence flag on this bundle. That means what has been recorded is internally consistent — it does not mean the bundle is complete, and it does not mean every operation on it has been paid. The states above say how far it has got."));

      box.appendChild(el("h3", "sub", "Everything ever recorded against this bundle"));
      box.appendChild(el("p", "hint", "Append-only: nothing here has been edited or deleted, including the entries that were superseded or refused."));
      var trail = el("table", "breakdown board");
      var thead2 = el("thead");
      var hrow2 = el("tr");
      ["Entry", "Kind", "Op", "Operator", "Pieces", "Rate/pc", "Rate from", "Shift", "Recorded at", "Note"].forEach(function (h) { hrow2.appendChild(el("th", null, h)); });
      thead2.appendChild(hrow2);
      trail.appendChild(thead2);
      var tbody = el("tbody");
      payload.entries.forEach(function (entry) {
        var row = el("tr", entry.kind === "scan" || entry.kind === "correction" ? null : "refused");
        cell(row, "#" + entry.id, "mono");
        cell(row, entry.kind, "mono");
        cell(row, entry.opCode, "mono");
        cell(row, entry.operator, "mono");
        cell(row, entry.pieces, "num");
        cell(row, entry.rate.milliMinor / 1000, "num");
        cell(row, entry.rate.from, "mono");
        cell(row, entry.shiftDate, "mono");
        cell(row, entry.recordedAt, "mono");
        cell(row, (entry.supersedes ? "supersedes #" + entry.supersedes + ". " : "") + (entry.reason || ""));
        tbody.appendChild(row);
      });
      trail.appendChild(tbody);
      var wrap2 = el("div", "tablewrap");
      wrap2.appendChild(trail);
      box.appendChild(wrap2);

      box.appendChild(el("h3", "sub", "The ticket"));
      var ticketBox = el("div", "ticketbox");
      var img = el("img");
      img.src = "/api/ticket.svg" + query({ ticket: payload.bundle.ticket });
      img.alt = "Bundle ticket " + payload.bundle.ticket;
      ticketBox.appendChild(img);
      box.appendChild(ticketBox);

      box.appendChild(correctionForm(payload));
      flash("");
    }).catch(function (err) { clear(box); fail(err); });
  }

  function correctionForm(payload) {
    var wrap = el("div");
    wrap.appendChild(el("h3", "sub", "Correct an entry"));
    wrap.appendChild(el("p", "hint", "A correction appends a new entry that supersedes the old one, with a reason. The original stays in the register. Only the piece count changes: a correction cannot move work to another operator, another bundle or another shift, and it cannot reprice it — it keeps the rate the original was recorded at. To move work, cancel it here with nought pieces and scan it to the right operator."));
    var payable = payload.entries.filter(function (entry) {
      if (entry.kind !== "scan" && entry.kind !== "correction") return false;
      return !payload.entries.some(function (other) { return other.kind === "correction" && other.supersedes === entry.id; });
    });
    var row = el("div", "row3");

    var f1 = el("div", "field");
    var l1 = el("label", null, "Entry to correct");
    l1.setAttribute("for", "corr-entry");
    f1.appendChild(l1);
    var select = el("select");
    select.id = "corr-entry";
    fillSelect(select, payable.map(function (entry) {
      return { value: String(entry.id), label: "#" + entry.id + " · " + entry.opCode + " · " + entry.operator + " · " + entry.pieces + " pcs" };
    }), "— choose an entry —", "");
    f1.appendChild(select);
    row.appendChild(f1);

    var f2 = el("div", "field");
    var l2 = el("label", null, "Corrected pieces (nought cancels it)");
    l2.setAttribute("for", "corr-pieces");
    f2.appendChild(l2);
    var inpWrap = el("div", "inp");
    var pieces = el("input");
    pieces.type = "number";
    pieces.id = "corr-pieces";
    pieces.min = "0";
    pieces.max = String(payload.bundle.pieces);
    pieces.step = "1";
    inpWrap.appendChild(pieces);
    f2.appendChild(inpWrap);
    row.appendChild(f2);

    var f3 = el("div", "field");
    var l3 = el("label", null, "Reason");
    l3.setAttribute("for", "corr-reason");
    f3.appendChild(l3);
    var reasonWrap = el("div", "inp");
    var reason = el("input");
    reason.type = "text";
    reason.id = "corr-reason";
    reason.placeholder = "three pieces went to rework";
    reasonWrap.appendChild(reason);
    f3.appendChild(reasonWrap);
    row.appendChild(f3);
    wrap.appendChild(row);

    var btnrow = el("div", "btnrow");
    var button = el("button", "btn ghost", "Append the correction");
    button.type = "button";
    button.addEventListener("click", function () {
      if (!select.value) { fail(new Error("choose the entry to correct")); return; }
      api("POST", "/api/correction", {
        supersedes: Number(select.value),
        pieces: pieces.value === "" ? 0 : Number(pieces.value),
        reason: reason.value
      }).then(function (entry) {
        flash("Correction appended as entry #" + entry.id + ", superseding #" + entry.supersedes + ".", "ok");
        showBundle(payload.bundle.ticket);
        return refresh();
      }).catch(fail);
    });
    btnrow.appendChild(button);
    wrap.appendChild(btnrow);
    return wrap;
  }

  byId("bundle-go").addEventListener("click", function () {
    var ticket = byId("bundle-ticket").value.trim();
    if (!ticket) { fail(new Error("type or scan a bundle ticket")); return; }
    showBundle(ticket);
  });
  byId("bundle-ticket").addEventListener("change", function () {
    if (byId("bundle-ticket").value.trim()) byId("bundle-go").click();
  });

  /* ---------- work in progress ---------- */

  function wipFilter() {
    return { line: byId("wip-line").value, lot: byId("wip-lot").value, style: byId("wip-style").value };
  }

  function drawWIP() {
    var box = byId("wip-out");
    api("GET", "/api/wip" + query(wipFilter())).then(function (wip) {
      clear(box);
      var counts = el("div", "counts");
      [["Bundles in view", wip.bundles, ""], ["Pieces in view", wip.pieces, ""]].forEach(function (c) {
        var node = el("div", "c " + c[2]);
        node.appendChild(el("div", "n", c[1]));
        node.appendChild(el("div", "l", c[0]));
        counts.appendChild(node);
      });
      box.appendChild(counts);

      if (wip.unreadable && wip.unreadable.length) {
        var alarm = el("div", "alarm");
        alarm.appendChild(el("h3", null, "Bundles that could not be read at all"));
        alarm.appendChild(el("p", null, "These are listed rather than counted as having nothing outstanding."));
        alarm.appendChild(drawFlags(wip.unreadable));
        box.appendChild(alarm);
      }

      if (!wip.styles.length) {
        box.appendChild(el("p", "empty", "No bundles match this filter. That is a filter result, not a statement that there is no work in progress."));
        return;
      }

      wip.styles.forEach(function (style) {
        box.appendChild(el("h3", "sub", style.style + " · " + style.name + " · " + style.bundles + " bundles, " + style.pieces + " pieces"));
        var table = el("table", "breakdown board");
        var thead = el("thead");
        var hrow = el("tr");
        ["Seq", "Op", "Operation", "Rate/pc", "Recorded", "Pieces", "Not recorded", "Pieces", "Declared not done", "Pieces", "Earned"].forEach(function (h, i) {
          hrow.appendChild(el("th", i >= 4 ? "num" : null, h));
        });
        thead.appendChild(hrow);
        table.appendChild(thead);
        var body = el("tbody");
        style.operations.forEach(function (op) {
          var row = el("tr");
          cell(row, op.seq, "num");
          cell(row, op.code, "mono");
          cell(row, op.name);
          cell(row, op.rateText, "num");
          cell(row, op.bundlesRecorded, "num");
          cell(row, op.piecesRecorded, "num");
          cell(row, op.bundlesNotRecorded, "num unknown");
          cell(row, op.piecesNotRecorded, "num unknown");
          cell(row, op.bundlesNotDone, "num");
          cell(row, op.piecesNotDone, "num");
          cell(row, money(op.earnedMinor), "num");
          body.appendChild(row);
        });
        table.appendChild(body);
        var wrap = el("div", "tablewrap");
        wrap.appendChild(table);
        box.appendChild(wrap);
      });
      box.appendChild(el("p", "note", wip.note));
      flash("");
    }).catch(function (err) { clear(box); fail(err); });
  }

  ["wip-line", "wip-lot", "wip-style"].forEach(function (id) {
    byId(id).addEventListener("change", drawWIP);
  });

  /* ---------- payout ---------- */

  function payoutParams() {
    return { shift: byId("payout-shift").value, line: byId("payout-line").value };
  }

  function drawPayout() {
    var box = byId("payout-out");
    var params = payoutParams();
    if (!params.shift) { fail(new Error("choose the shift date the sheet covers")); return; }
    byId("payout-csv").href = "/api/payout.csv" + query(params);
    api("GET", "/api/payout" + query(params)).then(function (sheet) {
      clear(box);
      var wrap = el("div", "sheet");

      if (sheet.problems && sheet.problems.length) {
        var alarm = el("div", "alarm");
        alarm.appendChild(el("h3", null, "Do not pay this sheet"));
        alarm.appendChild(el("p", null, "The register itself has problems; the figures below cannot be relied on until they are settled."));
        wrap.appendChild(alarm);
      }
      if (!sheet.reconciles) {
        var bad = el("div", "alarm");
        bad.appendChild(el("h3", null, "This sheet does not add up"));
        bad.appendChild(el("p", null, "The total does not equal the sum of the lines on it. Do not pay it."));
        wrap.appendChild(bad);
      }

      var counts = el("div", "counts");
      [
        ["Paid lines", sheet.lines, ""],
        ["Pieces", sheet.pieces, ""],
        ["Sheet total", money(sheet.totalMinor), "green"],
        ["Open sequence gaps", sheet.openGaps, sheet.openGaps ? "amber" : ""],
        ["Nothing recorded", sheet.noScansRecorded.length, sheet.noScansRecorded.length ? "amber" : ""]
      ].forEach(function (c) {
        var node = el("div", "c " + c[2]);
        node.appendChild(el("div", "n", c[1]));
        node.appendChild(el("div", "l", c[0]));
        counts.appendChild(node);
      });
      wrap.appendChild(counts);
      wrap.appendChild(el("p", "who", (sheet.unit.name || "this unit") + " · " + sheet.shiftDate + " · line " +
        (sheet.filter.line || "all") + " · built " + sheet.generatedAt));

      sheet.operators.forEach(function (operator) {
        wrap.appendChild(el("h3", null, operator.code + " · " + operator.name + (operator.line ? " · " + operator.line : "")));
        if (operator.note) {
          var note = el("div", "unrecorded");
          note.appendChild(el("strong", null, "Nothing paid on this shift. "));
          note.appendChild(document.createTextNode(operator.note));
          wrap.appendChild(note);
        }
        var table = el("table", "breakdown board");
        var thead = el("thead");
        var hrow = el("tr");
        ["Entry", "Bundle", "Size", "Seq", "Op", "Operation", "Pieces", "Rate/pc", "Rate from", "Amount", "Note"].forEach(function (h, i) {
          hrow.appendChild(el("th", (i === 3 || i === 6 || i === 7 || i === 9) ? "num" : null, h));
        });
        thead.appendChild(hrow);
        table.appendChild(thead);
        var body = el("tbody");
        (operator.lines || []).concat(operator.refused || []).forEach(function (line) {
          var paid = line.kind === "scan" || line.kind === "correction";
          var refused = !paid || line.amountMinor === 0;
          var row = el("tr", refused ? "refused" : null);
          cell(row, "#" + line.entryId, "mono");
          cell(row, line.ticket, "mono");
          cell(row, line.size, "mono");
          cell(row, line.opSeq, "num");
          cell(row, line.opCode, "mono");
          cell(row, line.opName);
          cell(row, line.pieces, "num");
          cell(row, line.rateText, "num");
          cell(row, line.rateFrom, "mono");
          cell(row, refused ? money(0) + " (not paid)" : money(line.amountMinor), "num");
          var parts = [];
          if (!paid) parts.push(line.kindLabel + ".");
          if (line.reason) parts.push(line.reason + ".");
          if (line.lateDays > 1) parts.push("Recorded " + line.lateDays + " days after the shift.");
          if (line.rateNote) parts.push("Rate sheet: " + line.rateNote + ".");
          cell(row, parts.join(" "));
          body.appendChild(row);
        });
        var totalRow = el("tr", "total");
        var spacer = el("td");
        spacer.colSpan = 9;
        totalRow.appendChild(spacer);
        cell(totalRow, money(operator.totalMinor), "num total");
        cell(totalRow, operator.pieces + " pieces paid");
        body.appendChild(totalRow);
        table.appendChild(body);
        var tw = el("div", "tablewrap");
        tw.appendChild(table);
        wrap.appendChild(tw);
      });

      if (sheet.noScansRecorded.length) {
        wrap.appendChild(el("h3", null, "Operators on this line with nothing recorded for this shift"));
        sheet.noScansRecorded.forEach(function (operator) {
          var node = el("div", "unrecorded");
          node.appendChild(el("strong", null, operator.code + " · " + operator.name + " — not recorded. "));
          node.appendChild(document.createTextNode(operator.note));
          wrap.appendChild(node);
        });
      }

      wrap.appendChild(el("p", "note", sheet.note));
      wrap.appendChild(el("p", "hint", "Rounding: " + sheet.rounding));
      box.appendChild(wrap);
      flash("");
    }).catch(function (err) { clear(box); fail(err); });
  }

  byId("payout-go").addEventListener("click", drawPayout);
  byId("payout-shift").addEventListener("change", drawPayout);
  byId("payout-line").addEventListener("change", drawPayout);

  /* ---------- missed scans ---------- */

  function drawGaps() {
    var box = byId("gaps-out");
    var params = { line: byId("gaps-line").value, lot: byId("gaps-lot").value };
    byId("gaps-csv").href = "/api/reconcile.csv" + query(params);
    api("GET", "/api/reconcile" + query(params)).then(function (rec) {
      clear(box);
      var counts = el("div", "counts");
      [
        ["Bundles examined", rec.bundles, ""],
        ["Bundles with a gap", rec.bundlesWithGaps, rec.bundlesWithGaps ? "amber" : "green"],
        ["Rows to settle", rec.rows.length, rec.rows.length ? "amber" : "green"],
        ["At risk if these are missed scans", money(rec.atRiskMinor), rec.atRiskMinor ? "red" : ""]
      ].forEach(function (c) {
        var node = el("div", "c " + c[2]);
        node.appendChild(el("div", "n", c[1]));
        node.appendChild(el("div", "l", c[0]));
        counts.appendChild(node);
      });
      box.appendChild(counts);

      if (rec.unreadable && rec.unreadable.length) {
        var alarm = el("div", "alarm");
        alarm.appendChild(el("h3", null, "Bundles that could not be checked at all"));
        alarm.appendChild(drawFlags(rec.unreadable));
        box.appendChild(alarm);
      }

      if (!rec.rows.length) {
        box.appendChild(el("p", "empty", rec.bundles === 0
          ? "No bundles match this filter, so nothing was checked. This is not a finding that no work was lost."
          : "No bundle in this filter has skipped an operation. That is a statement about the " + rec.bundles + " bundles examined and about nothing else — a bundle nobody has scanned at all has no sequence to be out of."));
      } else {
        var table = el("table", "breakdown board");
        var thead = el("thead");
        var hrow = el("tr");
        ["Bundle", "Size", "Style", "Line", "Pieces", "Seq", "Op", "Operation", "Rate/pc", "Would pay", "Finished", "Rule"].forEach(function (h, i) {
          hrow.appendChild(el("th", (i === 4 || i === 5 || i === 8 || i === 9) ? "num" : null, h));
        });
        thead.appendChild(hrow);
        table.appendChild(thead);
        var body = el("tbody");
        rec.rows.forEach(function (row) {
          var tr = el("tr");
          cell(tr, row.ticket, "mono");
          cell(tr, row.size, "mono");
          cell(tr, row.style, "mono");
          cell(tr, row.line || "—");
          cell(tr, row.pieces, "num");
          cell(tr, row.opSeq, "num");
          cell(tr, row.opCode, "mono");
          cell(tr, row.opName);
          cell(tr, row.rateText, "num");
          cell(tr, money(row.wouldPayMinor), "num");
          var td = el("td");
          td.appendChild(el("span", "chip " + (row.finished ? "red" : "amber"), row.finished ? "off the line" : "still on the line"));
          tr.appendChild(td);
          cell(tr, row.rule);
          body.appendChild(tr);
        });
        table.appendChild(body);
        var wrap = el("div", "tablewrap");
        wrap.appendChild(table);
        box.appendChild(wrap);
      }
      box.appendChild(el("p", "note", rec.note));
      flash("");
    }).catch(function (err) { clear(box); fail(err); });
  }

  byId("gaps-go").addEventListener("click", drawGaps);
  byId("gaps-line").addEventListener("change", drawGaps);
  byId("gaps-lot").addEventListener("change", drawGaps);

  /* ---------- cut lots and tickets ---------- */

  function parseSizes(raw) {
    var out = [];
    raw.split(/[,\n;]+/).forEach(function (chunk) {
      var text = chunk.trim();
      if (!text) return;
      var parts = text.split(/\s+/);
      if (parts.length < 2) throw new Error("\"" + text + "\" is not a size and a quantity; write them as \"M 100\"");
      var pieces = Number(parts[parts.length - 1]);
      if (!isFinite(pieces) || pieces <= 0 || Math.floor(pieces) !== pieces) {
        throw new Error("\"" + parts[parts.length - 1] + "\" is not a whole number of pieces");
      }
      out.push({ size: parts.slice(0, parts.length - 1).join("-"), pieces: pieces });
    });
    if (!out.length) throw new Error("give at least one size and quantity, like \"M 100\"");
    return out;
  }

  byId("lot-go").addEventListener("click", function () {
    var sizes;
    try { sizes = parseSizes(byId("lot-sizes").value); } catch (err) { fail(err); return; }
    api("POST", "/api/lot", {
      lot: byId("lot-number").value.trim(),
      style: byId("lot-style").value,
      colour: byId("lot-colour").value.trim(),
      order: byId("lot-order").value.trim(),
      cutOn: byId("lot-cuton").value,
      line: byId("lot-line").value.trim(),
      piecesPerBundle: Number(byId("lot-perbundle").value || 0),
      sizes: sizes
    }).then(function (result) {
      flash("Cut lot " + result.lot.number + ": " + result.bundles.length + " bundles, " + result.pieces + " pieces. Print the tickets below.", "ok");
      return refresh().then(function () {
        byId("print-lot").value = result.lot.number;
        printSizes();
        showTickets();
      });
    }).catch(fail);
  });

  function printSizes() {
    var lot = byId("print-lot").value;
    var sizes = [];
    (state && state.bundles ? state.bundles : []).forEach(function (b) {
      if (b.lot === lot && sizes.indexOf(b.size) < 0) sizes.push(b.size);
    });
    fillSelect(byId("print-size"), sizes.map(function (s) { return { value: s, label: s }; }), "— every size —", "");
  }

  function showTickets() {
    var box = byId("print-out");
    clear(box);
    var lot = byId("print-lot").value;
    if (!lot) { fail(new Error("choose a cut lot")); return; }
    var wrap = el("div", "ticketbox");
    var img = el("img");
    img.src = "/api/tickets.svg" + query({ lot: lot, size: byId("print-size").value });
    img.alt = "Bundle tickets for cut lot " + lot;
    img.addEventListener("error", function () {
      clear(box);
      box.appendChild(el("p", "empty", "No tickets could be drawn for that cut lot and size."));
    });
    wrap.appendChild(img);
    box.appendChild(wrap);
    box.appendChild(el("p", "hint", "Print this page to get the tickets. The rate printed on each coupon is the rate on today's bill; what gets paid is the rate snapshotted onto the scan when it is recorded, which is what the payout sheet shows."));
    flash("");
  }

  byId("print-go").addEventListener("click", showTickets);
  byId("print-lot").addEventListener("change", printSizes);

  /* ---------- setup ---------- */

  byId("unit-go").addEventListener("click", function () {
    api("POST", "/api/unit", {
      name: byId("unit-name").value.trim(),
      market: byId("unit-market").value,
      shiftHours: byId("unit-hours").value.trim()
    }).then(function (payload) {
      state = payload;
      draw();
      flash("Saved.", "ok");
    }).catch(fail);
  });

  byId("example-go").addEventListener("click", function () {
    api("POST", "/api/example").then(function (payload) {
      state = payload;
      draw();
      flash("The worked example is loaded. Every figure in it is made up for the demonstration — the rates are not a recommendation. Scan LOT-1001-M-01 to see it work.", "ok");
    }).catch(fail);
  });

  byId("op-go").addEventListener("click", function () {
    api("POST", "/api/operator", {
      code: byId("op-code").value.trim(),
      name: byId("op-name").value.trim(),
      line: byId("op-line").value.trim(),
      active: byId("op-active").value === "yes"
    }).then(function () {
      flash("Saved.", "ok");
      byId("op-code").value = "";
      byId("op-name").value = "";
      return refresh();
    }).catch(fail);
  });

  function parseOperations(raw, from, note) {
    var out = [];
    raw.split(/\n+/).forEach(function (line) {
      var text = line.trim();
      if (!text) return;
      var parts = text.split(/\s+/);
      if (parts.length < 4) throw new Error("\"" + text + "\" is not \"sequence code name rate\"");
      var seq = Number(parts[0]);
      var rate = Number(parts[parts.length - 1]);
      if (!isFinite(seq) || seq <= 0 || Math.floor(seq) !== seq) throw new Error("\"" + parts[0] + "\" is not a sequence number");
      if (!isFinite(rate) || rate <= 0) throw new Error("\"" + parts[parts.length - 1] + "\" is not a piece rate");
      out.push({
        seq: seq,
        code: parts[1],
        name: parts.slice(2, parts.length - 1).join(" "),
        rate: { milliMinor: Math.round(rate * 1000), from: from, note: note }
      });
    });
    if (!out.length) throw new Error("a style needs at least one operation");
    return out;
  }

  byId("style-go").addEventListener("click", function () {
    var operations;
    try {
      operations = parseOperations(byId("style-ops").value, byId("style-from").value, byId("style-note").value.trim());
    } catch (err) { fail(err); return; }
    api("POST", "/api/style", {
      code: byId("style-code").value.trim(),
      name: byId("style-name").value.trim(),
      operations: operations
    }).then(function (style) {
      flash("Style " + style.code + " saved with " + style.operations.length + " operations.", "ok");
      return refresh();
    }).catch(fail);
  });

  byId("style-load").addEventListener("change", function () {
    var code = byId("style-load").value;
    if (!code) {
      byId("style-code").value = "";
      byId("style-name").value = "";
      byId("style-ops").value = "";
      return;
    }
    var style = (state.styles || []).filter(function (s) { return s.code === code; })[0];
    if (!style) return;
    byId("style-code").value = style.code;
    byId("style-name").value = style.name;
    byId("style-ops").value = style.operations.map(function (op) {
      return op.seq + " " + op.code + " " + op.name + " " + (op.rate.milliMinor / 1000);
    }).join("\n");
    if (style.operations.length) {
      byId("style-from").value = style.operations[0].rate.from || "";
      byId("style-note").value = style.operations[0].rate.note || "";
    }
  });

  /* ---------- go ---------- */

  refresh().then(function () {
    if (!state.styles.length) {
      flash("Nothing in the register yet. Under “Setup & data” you can load a worked example to see how it behaves, or type in your own style bill and operators.", null);
      showTab("setup");
    }
  }).catch(fail);
})();
