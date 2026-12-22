/* Artisan Payment & Wage Ledger — the local interface.
 *
 * Every rule lives in the Go package behind /api. This file reads the answers
 * and draws them. It works out nothing for itself, and in particular it does
 * no arithmetic on money: a JavaScript number is a binary float, so an amount
 * typed here is sent as the text it was typed as and parsed once, in Go, into
 * whole paise. Amounts come back as integer minor units and this file only
 * formats them — integer division by a hundred, which is exact.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * an artisan's name, a note or a bank narration is whatever somebody typed, and
 * it goes into the page as text and never as markup. */
(function () {
  "use strict";

  /* ---------- small helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) {
    while (node.firstChild) node.removeChild(node.firstChild);
  }

  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message;
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (key) {
      var value = params[key];
      if (value === undefined || value === null || value === "") return;
      parts.push(encodeURIComponent(key) + "=" + encodeURIComponent(value));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body, asText) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = asText ? "text/csv" : "application/json";
      options.body = asText ? body : JSON.stringify(body);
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

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  /* ---------- formatting, with no float anywhere ---------- */

  var state = null;

  function symbol() { return state ? state.symbol : "₹"; }
  function indianGrouping() { return !state || state.settings.currency === "INR"; }

  function groupDigits(digits) {
    if (!indianGrouping()) {
      var out = "";
      for (var i = 0; i < digits.length; i++) {
        if (i > 0 && (digits.length - i) % 3 === 0) out += ",";
        out += digits.charAt(i);
      }
      return out;
    }
    if (digits.length <= 3) return digits;
    var head = digits.slice(0, digits.length - 3), tail = digits.slice(digits.length - 3), parts = [];
    while (head.length > 2) { parts.unshift(head.slice(head.length - 2)); head = head.slice(0, head.length - 2); }
    if (head) parts.unshift(head);
    return parts.join(",") + "," + tail;
  }

  /* money takes whole minor units — paise or centavos — and never divides by
     anything but a hundred, which an integer survives exactly. */
  function money(minor) {
    var value = Number(minor) || 0;
    var sign = value < 0 ? "-" : "";
    if (value < 0) value = -value;
    var whole = Math.floor(value / 100), frac = value % 100;
    return sign + symbol() + groupDigits(String(whole)) + "." + (frac < 10 ? "0" + frac : String(frac));
  }

  /* plain renders minor units with no symbol and no grouping, for a form field
     that will be sent straight back as text. It doubles as the percentage
     formatter for a withholding rate, because basis points are hundredths of a
     per cent exactly as paise are hundredths of a rupee. */
  function plain(minor) {
    var value = Number(minor) || 0;
    var sign = value < 0 ? "-" : "";
    if (value < 0) value = -value;
    var frac = value % 100;
    return sign + String(Math.floor(value / 100)) + "." + (frac < 10 ? "0" + frac : String(frac));
  }

  /* qty takes whole thousandths of a unit. */
  function qty(thousandths) {
    var value = Number(thousandths) || 0;
    var sign = value < 0 ? "-" : "";
    if (value < 0) value = -value;
    var whole = Math.floor(value / 1000), frac = value % 1000;
    if (frac === 0) return sign + String(whole);
    var text = String(frac);
    while (text.length < 3) text = "0" + text;
    while (text.charAt(text.length - 1) === "0") text = text.slice(0, text.length - 1);
    return sign + String(whole) + "." + text;
  }

  /* ---------- theme ---------- */

  (function themer() {
    var root = document.documentElement;
    function stored() { try { return localStorage.getItem("omsme-theme"); } catch (e) { return null; } }
    function current() {
      var t = root.getAttribute("data-theme");
      if (t) return t;
      return (window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches) ? "dark" : "light";
    }
    function paint(button) {
      if (!button) return;
      var dark = current() === "dark";
      button.textContent = dark ? "☀ Light" : "☾ Dark";
      button.setAttribute("aria-label", dark ? "Switch to light theme" : "Switch to dark theme");
    }
    var button = document.querySelector("[data-themer]");
    if (!button) return;
    paint(button);
    button.addEventListener("click", function () {
      var next = current() === "dark" ? "light" : "dark";
      root.setAttribute("data-theme", next);
      try { localStorage.setItem("omsme-theme", next); } catch (e) { /* private mode */ }
      paint(button);
    });
    if (window.matchMedia) {
      window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", function () {
        if (!stored()) paint(button);
      });
    }
  })();

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      var panel = byId("panel-" + button.getAttribute("data-tab"));
      if (panel) panel.hidden = !on;
    });
    if (name === "statement") drawStatement();
    if (name === "reconcile") drawReconciliation();
  }
  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });

  /* ---------- the panel ---------- */

  function drawPanel() {
    var body = byId("panel-table").querySelector("tbody");
    clear(body);
    var rows = state.panel || [];
    byId("panel-empty").hidden = rows.length > 0;
    byId("panel-table").parentNode.hidden = rows.length === 0;

    var owed = 0, debit = 0, open = 0;
    rows.forEach(function (row) {
      if (row.balance > 0) owed += row.balance;
      if (row.balance < 0) debit -= row.balance;
      open += row.unreconciled;

      var tr = el("tr", row.artisan.active ? "" : "off");
      var who = el("td");
      who.appendChild(el("strong", null, row.artisan.name));
      who.appendChild(el("span", "sub2", row.artisan.code + (row.artisan.active ? "" : " · off the panel")));
      tr.appendChild(who);
      tr.appendChild(el("td", null, [row.artisan.village, row.artisan.craft].filter(Boolean).join(" · ")));
      [row.earned, row.materials, row.advances, row.deducted, row.paid, row.balance].forEach(function (amount, index) {
        var cell = el("td", "num", money(amount));
        if (index === 5 && amount < 0) cell.className = "num debit";
        tr.appendChild(cell);
      });
      var last = el("td", "mono", row.lastLine || "—");
      if (row.unreconciled > 0) last.appendChild(el("span", "sub2", row.unreconciled + " payment(s) unreconciled"));
      tr.appendChild(last);

      var acts = el("td", "acts");
      var statement = el("button", null, "Statement");
      statement.addEventListener("click", function () {
        byId("st-artisan").value = row.artisan.code;
        show("statement");
      });
      acts.appendChild(statement);
      if (row.artisan.active) {
        var write = el("button", null, "Write a line");
        write.addEventListener("click", function () {
          byId("entry-artisan").value = row.artisan.code;
          show("write");
        });
        acts.appendChild(write);
      }
      tr.appendChild(acts);
      body.appendChild(tr);
    });

    var counts = byId("panel-counts");
    clear(counts);
    [["owed", "Still owed to the panel", money(owed)],
     ["debit", "Artisans in debit", money(debit)],
     ["open", "Payments unreconciled", String(open)]].forEach(function (triple) {
      var box = el("div", "c " + triple[0]);
      box.appendChild(el("div", "n", triple[2]));
      box.appendChild(el("div", "l", triple[1]));
      counts.appendChild(box);
    });
  }

  /* ---------- write a line ---------- */

  function fillSelect(select, options, value, label) {
    var chosen = select.value;
    clear(select);
    options.forEach(function (option) {
      var node = el("option", null, label ? label(option) : option.label);
      node.value = value ? value(option) : option.code;
      select.appendChild(node);
    });
    if (chosen) select.value = chosen;
  }

  function fillArtisanSelects() {
    [byId("entry-artisan"), byId("st-artisan")].forEach(function (select) {
      var chosen = select.value;
      var onlyActive = select.id === "entry-artisan";
      clear(select);
      (state.artisans || []).forEach(function (artisan) {
        if (onlyActive && !artisan.active) return;
        var node = el("option", null, artisan.name + " · " + artisan.code);
        node.value = artisan.code;
        select.appendChild(node);
      });
      if (chosen) select.value = chosen;
    });
  }

  function currentKind() { return byId("entry-kind").value; }

  function paintKind() {
    var kind = currentKind();
    byId("piece-fields").hidden = kind !== "piece";
    byId("payment-fields").hidden = kind !== "payment";
    byId("field-amount").hidden = kind === "piece";
    byId("ref-shape").hidden = kind !== "payment" || !byId("entry-ref").value;

    var hints = {
      piece: "the lot's value is worked out from the rate and the quantity",
      material: "what the material issued is worth",
      advance: "cash handed over before the work",
      deduction: "what is coming off, and it must say why",
      payment: "what actually left the account"
    };
    byId("amount-hint").textContent = hints[kind] || "";
    var notes = {
      piece: "anything the lot needs to say",
      material: "what was issued — cotton yarn, 3 kg",
      advance: "why the advance was given",
      deduction: "what the deduction is for — this one is required",
      payment: "anything the payout needs to say"
    };
    byId("note-hint").textContent = notes[kind] || "";
  }

  var extendTimer = null;
  function previewExtension() {
    var rate = byId("entry-rate").value.trim(), quantity = byId("entry-qty").value.trim();
    var out = byId("extension-value");
    if (!rate || !quantity) { out.textContent = "—"; return; }
    if (extendTimer) window.clearTimeout(extendTimer);
    extendTimer = window.setTimeout(function () {
      // The figure comes from Go. There is no second copy of the rounding rule
      // in this file to drift out of step with the one that is tested.
      api("GET", "/api/extend" + query({ rate: rate, qty: quantity })).then(function (payload) {
        out.textContent = money(payload.amount);
      }).catch(function (err) { out.textContent = err.message; });
    }, 180);
  }

  var refTimer = null;
  function previewRef() {
    var ref = byId("entry-ref").value.trim();
    var box = byId("ref-shape");
    if (!ref) { box.hidden = true; return; }
    if (refTimer) window.clearTimeout(refTimer);
    refTimer = window.setTimeout(function () {
      api("GET", "/api/classify-ref" + query({ ref: ref })).then(function (payload) {
        box.hidden = false;
        box.setAttribute("data-known", payload.shape.known ? "yes" : "no");
        box.textContent = payload.ref + " — " + payload.shape.note;
      }).catch(function () { box.hidden = true; });
    }, 180);
  }

  function clearEntryForm() {
    ["entry-amount", "entry-item", "entry-rate", "entry-qty", "entry-days", "entry-ref", "entry-note"].forEach(function (id) {
      byId(id).value = "";
    });
    byId("extension-value").textContent = "—";
    byId("ref-shape").hidden = true;
  }

  function saveEntry() {
    var kind = currentKind();
    var body = {
      artisan: byId("entry-artisan").value,
      kind: kind,
      on: byId("entry-on").value,
      note: byId("entry-note").value,
      item: kind === "piece" ? byId("entry-item").value : "",
      unit: kind === "piece" ? byId("entry-unit").value : "",
      rate: kind === "piece" ? byId("entry-rate").value : "",
      qty: kind === "piece" ? byId("entry-qty").value : "",
      days: kind === "piece" ? (parseInt(byId("entry-days").value, 10) || 0) : 0,
      amount: kind === "piece" ? "" : byId("entry-amount").value,
      ref: kind === "payment" ? byId("entry-ref").value : "",
      channel: kind === "payment" ? byId("entry-channel").value : ""
    };
    api("POST", "/api/entry", body).then(function (entry) {
      flash("Line " + entry.seq + " written: " + money(entry.amount) + " · " + entry.kind, "ok");
      clearEntryForm();
      return refresh();
    }).catch(fail);
  }

  /* ---------- statement ---------- */

  var lastStatement = null;

  function drawStatement() {
    var code = byId("st-artisan").value;
    var out = byId("statement-out");
    if (!code) { clear(out); out.appendChild(el("p", "empty", "Nobody is on the panel yet.")); return; }
    var params = { artisan: code, from: byId("st-from").value, to: byId("st-to").value };
    api("GET", "/api/statement" + query(params)).then(function (statement) {
      lastStatement = statement;
      renderStatement(statement, params);
    }).catch(fail);
  }

  function renderStatement(s, params) {
    var out = byId("statement-out");
    clear(out);

    var head = el("div", "stmt-head");
    head.appendChild(el("h3", null, s.artisan.name + " · " + s.artisan.code));
    head.appendChild(el("p", "where", [s.artisan.village, s.artisan.craft, s.artisan.handle].filter(Boolean).join(" · ")));
    head.appendChild(el("p", null, (s.collective || "This collective") + " · " +
      (s.from ? s.from : "the start of the account") + " to " + (s.to ? s.to : "today")));
    if (s.closedThrough) {
      head.appendChild(el("p", null, "This account is closed through " + s.closedThrough +
        ": a payment was made that day and no line can be written behind it."));
    }
    out.appendChild(head);

    var wrap = el("div", "tablewrap");
    var table = el("table", "ledger");
    var thead = el("thead");
    var hrow = el("tr");
    ["Line", "Date", "What", "Detail", "Credit", "Debit", "Balance", ""].forEach(function (name, index) {
      hrow.appendChild(el("th", index >= 4 && index <= 6 ? "num" : null, name));
    });
    thead.appendChild(hrow);
    table.appendChild(thead);

    var body = el("tbody");
    var opening = el("tr");
    opening.appendChild(el("td", "seq", "—"));
    opening.appendChild(el("td", null, s.from || ""));
    opening.appendChild(el("td", null, "Brought forward"));
    opening.appendChild(el("td"));
    opening.appendChild(el("td", "num"));
    opening.appendChild(el("td", "num"));
    opening.appendChild(el("td", "num", money(s.opening)));
    opening.appendChild(el("td"));
    body.appendChild(opening);

    (s.lines || []).forEach(function (line) {
      var e = line.entry;
      var tr = el("tr", e.corrects ? "correction" : (line.reversedBy ? "reversed" : ""));
      tr.appendChild(el("td", "seq", String(e.seq)));
      tr.appendChild(el("td", null, e.on));
      tr.appendChild(el("td", null, kindLabel(e.kind)));

      var detail = el("td");
      if (e.item) detail.appendChild(el("span", null, e.item + " · " + qty(e.qty) + " " + (e.unit || "piece") + " at " + money(e.rate)));
      if (e.ref) detail.appendChild(el("span", "why", (e.channel || "") + " " + e.ref));
      if (e.note) detail.appendChild(el("span", "why", e.note));
      if (e.reason) detail.appendChild(el("span", "why", "reason: " + e.reason));
      if (e.corrects) detail.appendChild(el("span", "why", "cancels line " + e.corrects));
      if (line.reversedBy) detail.appendChild(el("span", "why", "cancelled by line " + line.reversedBy));
      if (e.kind === "payment" && line.matchNote) detail.appendChild(el("span", "why", line.matchNote));
      if (e.postedOn && e.postedOn !== e.on) {
        detail.appendChild(el("span", "why", "written up on " + e.postedOn));
      }
      tr.appendChild(detail);

      // The kind decides the column, never a sign typed by anybody: only work
      // received is a credit. A reversal carries a negative amount, so a
      // cancelled lot lands in the debit column, which is what it is.
      var signed = e.kind === "piece" ? e.amount : -e.amount;
      var credit = el("td", "num credit"), debitCell = el("td", "num debit");
      if (signed >= 0) credit.textContent = money(signed);
      else debitCell.textContent = money(-signed);
      tr.appendChild(credit);
      tr.appendChild(debitCell);
      tr.appendChild(el("td", "num", money(line.running)));

      var acts = el("td", "acts");
      if (!e.corrects && !line.reversedBy) {
        var button = el("button", "danger", "Reverse");
        button.addEventListener("click", function () { askToReverse(e.seq); });
        acts.appendChild(button);
      }
      tr.appendChild(acts);
      body.appendChild(tr);
    });

    var total = el("tr", "total");
    total.appendChild(el("td", "seq"));
    total.appendChild(el("td"));
    total.appendChild(el("td", null, "Still owed"));
    total.appendChild(el("td"));
    total.appendChild(el("td", "num"));
    total.appendChild(el("td", "num"));
    total.appendChild(el("td", "num", money(s.closing)));
    total.appendChild(el("td"));
    body.appendChild(total);
    table.appendChild(body);
    wrap.appendChild(table);
    out.appendChild(wrap);

    var totals = el("div", "totals");
    [["Work received", s.totals.earned], ["Material issued", s.totals.materials],
     ["Advances paid", s.totals.advances], ["Deductions", s.totals.deducted],
     ["Payments sent", s.totals.paid], ["Still owed", s.closing]].forEach(function (pair) {
      var box = el("div");
      box.appendChild(el("div", "l", pair[0]));
      box.appendChild(el("div", "n", money(pair[1])));
      totals.appendChild(box);
    });
    out.appendChild(totals);

    out.appendChild(wageCheck(s.wage));
    out.appendChild(withholdingCheck(s.withholding));

    if ((s.caveats || []).length) {
      var list = el("ul", "caveats");
      s.caveats.forEach(function (caveat) { list.appendChild(el("li", null, caveat)); });
      out.appendChild(list);
    }

    out.appendChild(reverseBox());

    var row = el("div", "btnrow");
    var download = el("a", "btn ghost", "Download this statement as CSV");
    download.href = "/api/statement.csv" + query(params);
    download.setAttribute("download", "");
    row.appendChild(download);
    var print = el("button", "btn ghost", "Print");
    print.addEventListener("click", function () { window.print(); });
    row.appendChild(print);
    out.appendChild(row);
  }

  function kindLabel(code) {
    var found = (state.kinds || []).filter(function (k) { return k.code === code; })[0];
    return found ? found.label : code;
  }

  function wageCheck(wage) {
    var box = el("div", "check " + (!wage.possible ? "off" : (wage.meets ? "met" : "short")));
    box.appendChild(el("h4", null, "Minimum wage"));
    if (!wage.possible) {
      box.appendChild(el("p", null, wage.why));
    } else {
      var line = el("p");
      line.appendChild(el("span", "figure " + (wage.meets ? "met" : "short"), money(wage.perDay) + " a day"));
      line.appendChild(el("span", null, " over " + wage.days + " declared day(s), against a floor of " + money(wage.dailyRate) + " a day."));
      box.appendChild(line);
      if (!wage.meets) {
        box.appendChild(el("p", null, "Short by " + money(wage.shortfall) + " over the window."));
      }
      if (wage.source) box.appendChild(el("p", null, "Floor taken from: " + wage.source));
    }
    if (wage.lotsWithoutDays) {
      box.appendChild(el("p", null, wage.lotsWithoutDays + " lot(s) in this window carry no days of work and are outside the check."));
    }
    box.appendChild(el("span", "label", state.notice));
    return box;
  }

  function withholdingCheck(w) {
    var box = el("div", "check " + (w.active ? "" : "off"));
    box.appendChild(el("h4", null, "Withholding at source"));
    if (!w.active) {
      box.appendChild(el("p", null, w.why));
    } else {
      var line = el("p");
      line.appendChild(el("span", "figure", money(w.amount)));
      line.appendChild(el("span", null, " on " + money(w.gross) + " credited, at " + w.rate + (w.label ? " · " + w.label : "")));
      box.appendChild(line);
      box.appendChild(el("p", null, w.why));
      box.appendChild(el("p", null, "Actually posted as deduction lines in this window: " + money(w.alreadyDeducted) +
        ". The tool never posts a deduction by itself."));
      box.appendChild(el("p", null, "Since " + w.yearStart + ", the start of the tax year, your figures come to " + money(w.yearDue) +
        " and the deduction lines of every kind to " + money(w.yearDeducted) + "."));
    }
    box.appendChild(el("span", "label", state.notice));
    return box;
  }

  var reversing = 0;

  function reverseBox() {
    var box = el("div", "check");
    box.appendChild(el("h4", null, "Correct a line"));
    box.appendChild(el("p", null, "Nothing here is edited or deleted. Reversing a line appends its exact negation, " +
      "dated today, pointing at the line it cancels and carrying your reason. Then write the right line."));
    var field = el("div", "field");
    var label = el("label", null, "Reason the line is being cancelled");
    label.setAttribute("for", "reverse-reason");
    field.appendChild(label);
    var inp = el("div", "inp");
    var input = el("input");
    input.type = "text";
    input.id = "reverse-reason";
    input.placeholder = "the metres were measured before shrinking";
    inp.appendChild(input);
    field.appendChild(inp);
    box.appendChild(field);

    var row = el("div", "btnrow");
    var button = el("button", "btn primary", reversing ? "Reverse line " + reversing : "Pick a line to reverse above");
    button.disabled = !reversing;
    button.id = "reverse-confirm";
    button.addEventListener("click", function () {
      api("POST", "/api/reverse", { seq: reversing, reason: input.value }).then(function (entry) {
        flash("Line " + entry.seq + " cancels line " + entry.corrects + ".", "ok");
        reversing = 0;
        return refresh().then(drawStatement);
      }).catch(fail);
    });
    row.appendChild(button);
    box.appendChild(row);
    return box;
  }

  function askToReverse(seq) {
    reversing = seq;
    var button = byId("reverse-confirm");
    if (button) {
      button.disabled = false;
      button.textContent = "Reverse line " + seq;
      button.scrollIntoView({ block: "center" });
    }
    var reason = byId("reverse-reason");
    if (reason) reason.focus();
  }

  /* ---------- reconciliation ---------- */

  function drawReconciliation() {
    api("GET", "/api/reconciliation").then(renderReconciliation).catch(fail);
  }

  function renderReconciliation(rec) {
    var out = byId("reconcile-out");
    clear(out);

    var loaded = state.payouts || { rows: 0, warnings: [] };
    var summary = el("div", "recsum");
    [["Payout rows loaded", String(loaded.rows), ""],
     ["Payments in the register", String(rec.payments), ""],
     ["Matched on a reference", String((rec.matches || []).length), (rec.matches || []).length ? "good" : ""],
     ["Suggested, unconfirmed", String((rec.suggested || []).length), (rec.suggested || []).length ? "bad" : ""],
     ["Needs a look", String((rec.exceptions || []).length), (rec.exceptions || []).length ? "bad" : ""],
     ["Register total", money(rec.ledgerTotal), ""],
     ["Payout file total", money(rec.payoutTotal), ""],
     ["Difference", money(rec.difference), rec.difference ? "bad" : "good"]].forEach(function (triple) {
      var box = el("div", triple[2]);
      box.appendChild(el("div", "l", triple[0]));
      box.appendChild(el("div", "n", triple[1]));
      summary.appendChild(box);
    });
    out.appendChild(summary);

    if ((loaded.warnings || []).length) {
      out.appendChild(el("h3", "sub", "Rows the file could not be read from"));
      var warnings = el("ul", "warnlist");
      loaded.warnings.forEach(function (w) { warnings.appendChild(el("li", null, w)); });
      out.appendChild(warnings);
    }

    if (!loaded.rows) {
      out.appendChild(el("p", "empty", "No payout file is loaded. Until one is, every electronic payment in the register " +
        "is unreconciled: the register says money was sent because somebody typed that it was."));
      return;
    }

    if ((rec.matches || []).length) {
      out.appendChild(el("h3", "sub", "Matched on the reference"));
      rec.matches.forEach(function (m) { out.appendChild(matchCard(m, "evidence")); });
    }
    if ((rec.suggested || []).length) {
      out.appendChild(el("h3", "sub", "Suggested — not reconciled until you confirm it"));
      out.appendChild(el("p", "hint", "Confirm a suggestion by writing the payment line again with the reference from " +
        "your statement on it, or by reversing the line and writing it with the reference. A guess is never counted as a match."));
      rec.suggested.forEach(function (m) { out.appendChild(matchCard(m, "guess")); });
    }
    if ((rec.exceptions || []).length) {
      out.appendChild(el("h3", "sub", "Needs a look"));
      rec.exceptions.forEach(function (e) {
        var card = el("div", "rec " + (e.serious ? "serious" : ""));
        var head = el("div", "head");
        head.appendChild(el("span", "basis", e.code));
        if (e.ref) head.appendChild(el("span", "ref", e.ref));
        if (e.artisan) head.appendChild(el("span", null, e.artisan));
        card.appendChild(head);
        card.appendChild(el("p", null, e.what));
        out.appendChild(card);
      });
    }
  }

  function matchCard(m, tone) {
    var card = el("div", "rec " + tone);
    var head = el("div", "head");
    head.appendChild(el("span", "basis " + tone, m.basis));
    head.appendChild(el("span", "ref", m.ref || "no reference in the file"));
    head.appendChild(el("span", null, m.artisan));
    card.appendChild(head);
    card.appendChild(el("p", null, "Line " + m.seq + " on " + m.on + " against payout row " + m.row +
      (m.daysApart ? ", " + Math.abs(m.daysApart) + " day(s) apart" : "")));
    var figures = el("div", "figures");
    figures.textContent = "register " + money(m.ledgerAmount) + " · payout " + money(m.payoutAmount) +
      (m.difference ? " · difference " + money(m.difference) : "");
    card.appendChild(figures);
    if (m.note) card.appendChild(el("p", null, m.note));
    return card;
  }

  function importPayouts(file) {
    var reader = new FileReader();
    reader.onload = function () {
      api("POST", "/api/payouts.csv" + query({ name: file.name }), String(reader.result), true)
        .then(function (payload) {
          flash(payload.rows + " payout row(s) read from " + file.name + ". The file itself is not stored.", "ok");
          return refresh();
        })
        .then(drawReconciliation)
        .catch(fail);
    };
    reader.onerror = function () { flash("that file could not be read from your disk", "bad"); };
    reader.readAsText(file);
  }

  /* ---------- the panel list and the settings ---------- */

  function drawArtisans() {
    var out = byId("artisan-list");
    clear(out);
    var artisans = state.artisans || [];
    if (!artisans.length) {
      out.appendChild(el("p", "empty", "Nobody is on the panel yet."));
      return;
    }
    var list = el("div", "arlist");
    artisans.forEach(function (artisan) {
      var card = el("div", "ar " + (artisan.active ? "" : "off"));
      card.appendChild(el("h4", null, artisan.name));
      card.appendChild(el("p", null, [artisan.code, artisan.village, artisan.craft, artisan.handle, artisan.phone]
        .filter(Boolean).join(" · ")));
      var edit = el("button", null, "Edit");
      edit.addEventListener("click", function () {
        byId("ar-code").value = artisan.code;
        byId("ar-name").value = artisan.name;
        byId("ar-village").value = artisan.village || "";
        byId("ar-craft").value = artisan.craft || "";
        byId("ar-handle").value = artisan.handle || "";
        byId("ar-phone").value = artisan.phone || "";
      });
      card.appendChild(edit);
      var toggle = el("button", null, artisan.active ? "Take off the panel" : "Put back on the panel");
      toggle.addEventListener("click", function () {
        api("POST", "/api/artisan/panel" + query({ code: artisan.code, active: artisan.active ? "false" : "true" }))
          .then(function () {
            flash(artisan.name + (artisan.active ? " is off the panel. Their lines stay in the register." : " is back on the panel."), "ok");
            return refresh();
          }).catch(fail);
      });
      card.appendChild(toggle);
      list.appendChild(card);
    });
    out.appendChild(list);
  }

  function saveArtisan() {
    api("PUT", "/api/artisan", {
      code: byId("ar-code").value,
      name: byId("ar-name").value,
      village: byId("ar-village").value,
      craft: byId("ar-craft").value,
      handle: byId("ar-handle").value,
      phone: byId("ar-phone").value,
      notes: "",
      active: true
    }).then(function (artisan) {
      flash(artisan.name + " is on the panel as " + artisan.code + ".", "ok");
      ["ar-code", "ar-name", "ar-village", "ar-craft", "ar-handle", "ar-phone"].forEach(function (id) { byId(id).value = ""; });
      return refresh();
    }).catch(fail);
  }

  function fillSettings() {
    var s = state.settings;
    byId("set-collective").value = s.collective || "";
    byId("set-currency").value = s.currency;
    byId("set-writeup").value = s.writeUpDays;
    byId("set-match").value = s.matchWindowDays;
    byId("set-wage").value = s.minimumWage.dailyRate ? plain(s.minimumWage.dailyRate) : "";
    byId("set-wage-source").value = s.minimumWage.source || "";
    byId("set-wh-active").checked = !!s.withholding.active;
    byId("set-wh-label").value = s.withholding.label || "";
    byId("set-wh-rate").value = s.withholding.basisPoints ? plain(s.withholding.basisPoints) : "";
    byId("set-wh-per").value = s.withholding.perPaymentThreshold ? plain(s.withholding.perPaymentThreshold) : "";
    byId("set-wh-year").value = s.withholding.yearThreshold ? plain(s.withholding.yearThreshold) : "";
    byId("set-writeup").max = String(state.limits.maxWriteUpDays);
    byId("set-match").max = String(state.limits.maxMatchWindowDays);
  }

  function saveSettings() {
    api("PUT", "/api/settings", {
      collective: byId("set-collective").value,
      currency: byId("set-currency").value,
      writeUpDays: parseInt(byId("set-writeup").value, 10) || 0,
      matchWindowDays: parseInt(byId("set-match").value, 10) || 0,
      withholdingActive: byId("set-wh-active").checked,
      withholdingLabel: byId("set-wh-label").value,
      withholdingRate: byId("set-wh-rate").value || "0",
      withholdingPerPayment: byId("set-wh-per").value || "0",
      withholdingYearThreshold: byId("set-wh-year").value || "0",
      minimumWageDaily: byId("set-wage").value || "0",
      minimumWageSource: byId("set-wage-source").value
    }).then(function (payload) {
      state = payload;
      flash("Settings saved.", "ok");
      paintState();
    }).catch(fail);
  }

  /* ---------- wiring ---------- */

  function paintState() {
    byId("data-file").textContent = state.dataFile.split("/").pop();
    byId("data-file").title = state.dataFile;
    byId("data-file-full").textContent = state.dataFile;
    byId("amount-symbol").textContent = state.symbol;
    byId("rate-symbol").textContent = state.symbol;
    Array.prototype.forEach.call(document.querySelectorAll(".wage-symbol"), function (node) {
      node.textContent = state.symbol;
    });
    byId("write-rules").textContent =
      "A line cannot be dated in the future, cannot be dated more than " + state.limits.writeUpDays +
      " day(s) ago, and cannot be written behind a payment on that account that still stands. " +
      "Amounts are held as whole " + state.minorName + " and nothing here is ever edited or deleted." +
      (state.settings.currency === "INR" ? " For an employee in India, all deductions from one wage period together, advances recovered included, may take at most half of that period's wages (Code on Wages, 2019, s.18). This tool does not stop you." : "");
    byId("lawnote").hidden = !state.labelNotice;
    byId("lawnote").firstElementChild.textContent = state.labelNotice;

    fillSelect(byId("entry-kind"), state.kinds);
    fillSelect(byId("entry-unit"), state.units);
    fillSelect(byId("entry-channel"), state.channels);
    fillSelect(byId("set-currency"), state.currencies);
    fillArtisanSelects();
    byId("set-currency").value = state.settings.currency;
    if (!byId("entry-on").value) byId("entry-on").value = state.today;
    paintKind();
    drawPanel();
    drawArtisans();
    fillSettings();
  }

  function refresh() {
    return api("GET", "/api/state").then(function (payload) {
      state = payload;
      paintState();
    });
  }

  byId("entry-kind").addEventListener("change", paintKind);
  byId("entry-rate").addEventListener("input", previewExtension);
  byId("entry-qty").addEventListener("input", previewExtension);
  byId("entry-ref").addEventListener("input", previewRef);
  byId("entry-save").addEventListener("click", saveEntry);
  byId("entry-clear").addEventListener("click", clearEntryForm);
  byId("ar-save").addEventListener("click", saveArtisan);
  byId("ar-clear").addEventListener("click", function () {
    ["ar-code", "ar-name", "ar-village", "ar-craft", "ar-handle", "ar-phone"].forEach(function (id) { byId(id).value = ""; });
  });
  byId("set-save").addEventListener("click", saveSettings);
  byId("new-label").addEventListener("click", function () {
    fillSettings(); // saved figures only, not half-typed ones
    byId("set-wh-label").value = state.newLabel;
    saveSettings();
  });
  ["st-artisan", "st-from", "st-to"].forEach(function (id) {
    byId(id).addEventListener("change", drawStatement);
  });
  byId("payout-file").addEventListener("change", function (event) {
    var file = event.target.files && event.target.files[0];
    if (file) importPayouts(file);
  });
  byId("payout-forget").addEventListener("click", function () {
    api("DELETE", "/api/payouts").then(function () {
      flash("The payout file has been forgotten. It was never written into your register.", "ok");
      return refresh();
    }).then(drawReconciliation).catch(fail);
  });

  refresh().catch(fail);
})();
