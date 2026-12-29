/* Senior/PWD Medicine Discount Till — the local interface.
 *
 * Every figure is worked out by the Go package behind /api; this file sends
 * what was typed, as typed, and draws the answers. It does no arithmetic on
 * money, so there is no second copy of the rules to drift out of step.
 *
 * Everything is built with createElement and textContent: a buyer's name is
 * whatever was typed and goes into the page as text, never as markup. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) {
          var err = new Error((payload && payload.error) || ("the till returned " + response.status));
          err.problems = payload && payload.problems;
          throw err;
        }
        return payload;
      });
    });
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  /* Display only: centavos -> "1,120.00". */
  function peso(c) {
    var neg = c < 0; c = Math.abs(c);
    var whole = String(Math.floor(c / 100)), frac = String(c % 100);
    if (frac.length < 2) frac = "0" + frac;
    whole = whole.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    return (neg ? "-" : "") + "₱" + whole + "." + frac;
  }
  /* Pre-fill form: "1120.00", which the server's parser reads back exactly. */
  function plain(c) {
    var frac = String(c % 100);
    return Math.floor(c / 100) + "." + (frac.length < 2 ? "0" + frac : frac);
  }

  var state = null;
  var supersedes = 0;
  var lineSeq = 0;

  /* ---------- tabs ---------- */
  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
    byId("panel-slip").hidden = true;
    if (name === "schedule") loadSchedule();
    if (name === "register") drawRegister();
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { flash(""); show(b.getAttribute("data-tab")); }); });

  /* ---------- state ---------- */
  function load() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      byId("data-path").textContent = s.dataFile;
      var cb = byId("chain-banner");
      cb.hidden = s.chain.ok;
      cb.textContent = s.chain.ok ? "" : "The register does not check out. " + s.chain.message + ".";
      var rb = byId("rates-banner");
      rb.hidden = !s.rulesChanged.length;
      rb.textContent = s.rulesChanged.length ? "Rates changed from the statutory defaults: " + s.rulesChanged.join("; ") + ". New sales are worked out on these; check them under Settings." : "";
      if (!byId("s-invdate").value) byId("s-invdate").value = s.today;
      byId("s-invdate").max = s.today;
      byId("s-rxdate").max = s.today;
      if (!byId("y-year").value) byId("y-year").value = s.today.slice(0, 4);
      fillSettings();
      drawRules();
      bookletHint();
      drawRegister();
    });
  }

  /* ---------- till ---------- */
  function idTypes() {
    var sel = byId("s-idtype"), cat = byId("s-category").value;
    clear(sel);
    var types = (state && state.idTypes[cat]) || [];
    if (!types.length) { var o = el("option", "", "Choose the category first"); o.value = ""; sel.appendChild(o); return; }
    if (types.length > 1) { var p = el("option", "", "Choose the ID shown"); p.value = ""; sel.appendChild(p); }
    types.forEach(function (t) { var o = el("option", "", t.label); o.value = t.code; sel.appendChild(o); });
  }
  function bookletHint() {
    if (!state) return;
    var cat = byId("s-category").value, r = state.settings.rules, text = "";
    if (cat === "SC") text = r.bookletSC ? "required by your settings" : "optional for seniors";
    if (cat === "PWD") text = r.bookletPWD ? "required for PWD buyers" : "not required by your settings";
    byId("booklet-rule").textContent = text;
  }
  byId("s-category").addEventListener("change", function () {
    // The ID type and number belong to the card for the old category: clear them.
    idTypes();
    byId("s-idno").value = "";
    byId("s-booklet").checked = false;
    bookletHint();
    schedulePreview();
  });

  function field(labelText, input, hint) {
    var f = el("div", "field");
    var l = el("label", "", labelText);
    l.htmlFor = input.id;
    if (hint) l.appendChild(el("span", "hint", " " + hint));
    f.appendChild(l);
    f.appendChild(input);
    return f;
  }
  function textInput(cls, placeholder, mode) {
    var i = el("input", cls);
    i.type = "text";
    i.id = cls + "-" + lineSeq;
    if (placeholder) i.placeholder = placeholder;
    if (mode) i.inputMode = mode;
    return i;
  }
  function check(cls, labelText) {
    var l = el("label", "check");
    var i = el("input", cls);
    i.type = "checkbox";
    l.appendChild(i);
    l.appendChild(document.createTextNode(" " + labelText));
    return l;
  }

  function addLine(v) {
    lineSeq++;
    v = v || {};
    var card = el("div", "line");
    var head = el("div", "line-head");
    head.appendChild(el("strong", "line-n", "Medicine"));
    var rm = el("button", "linkbtn", "Remove");
    rm.type = "button";
    rm.addEventListener("click", function () { card.remove(); numberLines(); schedulePreview(); });
    head.appendChild(rm);
    card.appendChild(head);

    var generic = textInput("l-generic", "generic name"), brand = textInput("l-brand", "if any"), strength = textInput("l-strength", "e.g. 500 mg");
    var qty = textInput("l-qty", "units", "numeric"), price = textInput("l-price", "VAT included if VAT-registered", "decimal");
    var promo = textInput("l-promo", "leave empty if none", "decimal"), share = textInput("l-share", "0", "numeric");
    var r1 = el("div", "row3");
    r1.appendChild(field("Generic name", generic));
    r1.appendChild(field("Brand", brand));
    r1.appendChild(field("Strength", strength));
    var r2 = el("div", "row2");
    r2.appendChild(field("Quantity", qty, "whole units"));
    r2.appendChild(field("Shelf price per unit (₱)", price));
    card.appendChild(r1);
    card.appendChild(r2);
    var checks = el("div", "checks");
    var rx = check("l-rx", "Prescription medicine (Rx)");
    var ex = check("l-exempt", "Already VAT-exempt medicine (on the FDA/BIR list)");
    checks.appendChild(rx);
    checks.appendChild(ex);
    card.appendChild(checks);
    var more = el("details", "more");
    more.appendChild(el("summary", "", "Promo price or supplier sharing"));
    var r3 = el("div", "row2");
    r3.appendChild(field("Promo price per unit (₱)", promo, "the buyer gets the promo or the 20%, never both"));
    r3.appendChild(field("Supplier's share of the discount (%)", share, "under a sharing agreement, RR 7-2026"));
    more.appendChild(r3);
    card.appendChild(more);

    generic.value = v.generic || ""; brand.value = v.brand || ""; strength.value = v.strength || "";
    qty.value = v.qty || "1"; price.value = v.unitPrice || ""; promo.value = v.promoUnitPrice || ""; share.value = v.supplierSharePct || "";
    rx.firstChild.checked = !!v.rx; ex.firstChild.checked = !!v.vatExemptItem;
    if (v.promoUnitPrice || v.supplierSharePct) more.open = true;
    byId("lines").appendChild(card);
    numberLines();
  }
  function numberLines() {
    var cards = byId("lines").querySelectorAll(".line");
    cards.forEach(function (c, i) { c.querySelector(".line-n").textContent = "Medicine " + (i + 1); });
  }

  function gather() {
    var lines = [];
    byId("lines").querySelectorAll(".line").forEach(function (c) {
      function v(cls) { return c.querySelector("." + cls).value; }
      lines.push({
        generic: v("l-generic"), brand: v("l-brand"), strength: v("l-strength"), qty: v("l-qty"), unitPrice: v("l-price"),
        vatExemptItem: c.querySelector(".l-exempt").checked, rx: c.querySelector(".l-rx").checked,
        promoUnitPrice: v("l-promo"), supplierSharePct: v("l-share")
      });
    });
    var anyRx = lines.some(function (l) { return l.rx; });
    byId("rx-box").hidden = !anyRx;
    return {
      invoiceNo: byId("s-invno").value, invoiceDate: byId("s-invdate").value, category: byId("s-category").value,
      buyerName: byId("s-name").value, idType: byId("s-idtype").value, idNumber: byId("s-idno").value,
      booklet: byId("s-booklet").checked, doctor: anyRx ? byId("s-doctor").value : "", doctorPrc: anyRx ? byId("s-docprc").value : "",
      rxDate: anyRx ? byId("s-rxdate").value : "", lines: lines, supersedes: supersedes
    };
  }

  var previewTimer = null;
  function schedulePreview() { clearTimeout(previewTimer); previewTimer = setTimeout(preview, 250); }
  byId("sale-form").addEventListener("input", schedulePreview);
  byId("sale-form").addEventListener("change", schedulePreview);

  function preview() {
    api("POST", "api/preview", gather()).then(function (p) {
      if (p.problems) drawProblems({ problems: p.problems }, "Still needed before this sale can be recorded");
      else drawPreview(p);
    }, function (err) { drawProblems(err, "Not worked out"); });
  }

  function drawProblems(err, title) {
    var box = byId("preview");
    clear(box);
    var wrap = el("div", "problems");
    wrap.appendChild(el("strong", "", title));
    var ul = el("ul");
    (err.problems || [err.message]).forEach(function (p) { ul.appendChild(el("li", "", p)); });
    wrap.appendChild(ul);
    box.appendChild(wrap);
  }

  function row(tbody, label, amount, cls) {
    var tr = el("tr", cls || "");
    tr.appendChild(el("td", "", label));
    tr.appendChild(el("td", "num", amount));
    tbody.appendChild(tr);
  }

  function drawPreview(p) {
    var s = p.sale, r = p.rules, box = byId("preview");
    clear(box);
    var main = el("div", "result-primary");
    main.appendChild(el("div", "k", "Amount due"));
    main.appendChild(el("div", "v", peso(s.due)));
    var how = r.vatRegistered ? "VAT-registered: VAT out first, then " + r.discountBP / 100 + "% off" : "Not VAT-registered: " + r.discountBP / 100 + "% off the shelf price";
    main.appendChild(el("div", "sub", how + ". Discount granted " + peso(s.discount) + "."));
    box.appendChild(main);
    p.warnings.forEach(function (w) { box.appendChild(el("p", "banner warn", "Check: " + w)); });

    s.lines.forEach(function (l, i) {
      var t = el("table", "breakdown");
      var cap = el("caption", "", (i + 1) + ". " + l.generic + (l.strength ? " " + l.strength : "") + " × " + l.qty);
      t.appendChild(cap);
      var tb = el("tbody");
      if (l.treatment === "promo") {
        row(tb, "Promo price (regular sale, no 20%)", peso(l.due));
        row(tb, "Statutory price would have been", peso(l.statutoryDue), "sub");
      } else {
        row(tb, "Shelf price", peso(l.gross));
        if (l.vat > 0) row(tb, "Less VAT: the sale is VAT-exempt", "-" + peso(l.vat), "sub");
        row(tb, "Less " + r.discountBP / 100 + "% of " + peso(l.net), "-" + peso(l.discount), "sub");
        if (l.supplier > 0) row(tb, "of which the supplier bears", peso(l.supplier), "sub");
        row(tb, "Line due", peso(l.due), "total");
      }
      t.appendChild(tb);
      box.appendChild(t);
      (l.notes || []).forEach(function (n) { box.appendChild(el("p", "linenote", n)); });
    });
  }

  byId("add-line").addEventListener("click", function () { addLine(); schedulePreview(); });

  byId("record").addEventListener("click", function () {
    var btn = byId("record");
    // Leaving an input to click here queues a preview; it must not paint over the answer.
    clearTimeout(previewTimer);
    btn.disabled = true;
    api("POST", "api/sale", gather()).then(function (out) {
      drawSlip(out);
      var msg = "Recorded as entry " + out.entry.seq + ".";
      if (out.warnings.length) msg += " Check: " + out.warnings.join("; ");
      flash(msg, out.warnings.length ? "" : "ok");
      resetForm();
      return load();
    }, function (err) {
      drawProblems(err, "Not recorded");
      flash("Not recorded: see the list under the form.", "bad");
    }).then(function () { btn.disabled = false; });
  });

  function drawSlip(out) {
    byId("slip-text").textContent = out.slip;
    var ul = byId("booklet-lines");
    clear(ul);
    if (!out.booklet.length) ul.appendChild(el("li", "", "No medicine at the statutory discount on this sale, so no booklet line."));
    out.booklet.forEach(function (b) { ul.appendChild(el("li", "", b)); });
    byId("panel-till").hidden = true;
    tabs.forEach(function (b) { byId("panel-" + b.getAttribute("data-tab")).hidden = true; });
    byId("panel-slip").hidden = false;
    byId("panel-slip").scrollIntoView();
  }

  function resetForm() {
    supersedes = 0;
    byId("correcting").hidden = true;
    byId("till-title").textContent = "New SC/PWD sale";
    ["s-invno", "s-name", "s-idno", "s-doctor", "s-docprc", "s-rxdate"].forEach(function (id) { byId(id).value = ""; });
    byId("s-category").value = "";
    byId("s-booklet").checked = false;
    idTypes();
    // "Today" is taken again for every sale, so a page left open overnight does not offer yesterday.
    byId("s-invdate").value = state ? state.today : "";
    clear(byId("lines"));
    addLine();
    clear(byId("preview"));
    byId("rx-box").hidden = true;
  }
  byId("reset").addEventListener("click", function () { resetForm(); flash(""); });
  byId("next-sale").addEventListener("click", function () { load().then(function () { resetForm(); show("till"); }); });
  byId("print-slip").addEventListener("click", function () {
    document.body.classList.add("print-slip");
    window.print();
  });
  window.addEventListener("afterprint", function () { document.body.classList.remove("print-slip"); });

  function startCorrection(entry) {
    var s = entry.sale;
    resetForm();
    supersedes = entry.seq;
    byId("till-title").textContent = "Correct entry " + entry.seq;
    var c = byId("correcting");
    clear(c);
    c.appendChild(document.createTextNode("This sale will supersede entry " + entry.seq + " (invoice " + s.invoiceNo + "). The old entry stays on the register, marked superseded. The correction is worked out on today's settings. "));
    var cancel = el("button", "linkbtn", "Cancel the correction");
    cancel.type = "button";
    cancel.addEventListener("click", function () { resetForm(); });
    c.appendChild(cancel);
    c.hidden = false;
    byId("s-category").value = s.category;
    idTypes();
    byId("s-idtype").value = s.idType;
    byId("s-idno").value = s.idNumber;
    byId("s-name").value = s.buyerName;
    byId("s-booklet").checked = s.booklet;
    byId("s-invno").value = s.invoiceNo;
    byId("s-invdate").value = s.invoiceDate;
    byId("s-doctor").value = s.doctor || "";
    byId("s-docprc").value = s.doctorPrc || "";
    byId("s-rxdate").value = s.rxDate || "";
    clear(byId("lines"));
    s.lines.forEach(function (l) {
      addLine({
        generic: l.generic, brand: l.brand, strength: l.strength, qty: String(l.qty), unitPrice: plain(l.unitPrice),
        vatExemptItem: l.vatExemptItem, rx: l.rx, promoUnitPrice: l.promoUnitPrice ? plain(l.promoUnitPrice) : "",
        supplierSharePct: l.supplierSharePct ? String(l.supplierSharePct) : ""
      });
    });
    bookletHint();
    show("till");
    preview();
  }

  /* ---------- register ---------- */
  ["r-month", "r-find", "r-show"].forEach(function (id) { byId(id).addEventListener("input", drawRegister); });

  function chip(text, cls) { return el("span", "chip " + cls, text); }

  function drawRegister() {
    if (!state) return;
    var list = byId("reg-list");
    clear(list);
    var month = byId("r-month").value, find = byId("r-find").value.toLowerCase().replace(/[^a-z0-9]/g, ""), showWhat = byId("r-show").value;
    var bySeq = {};
    state.entries.forEach(function (e) { bySeq[e.seq] = e; });
    var shown = 0;
    state.entries.slice().reverse().forEach(function (e) {
      var s = e.kind === "sale" ? e.sale : bySeq[e.target] && bySeq[e.target].sale;
      if (!s) return;
      if (month && s.invoiceDate.slice(0, 7) !== month) return;
      if (find && (s.buyerName + s.idNumber + s.invoiceNo).toLowerCase().replace(/[^a-z0-9]/g, "").indexOf(find) < 0) return;
      if (showWhat === "effective" && (e.kind !== "sale" || e.status.state !== "effective")) return;
      if (showWhat === "withdrawn" && e.kind === "sale" && e.status.state === "effective") return;
      shown++;
      list.appendChild(e.kind === "void" ? voidCard(e) : saleCard(e));
    });
    byId("reg-empty").hidden = shown > 0;
    byId("reg-empty").textContent = state.entries.length ? "No entries match." : "No sales recorded yet. Record one on the Till tab.";
  }

  function voidCard(e) {
    var card = el("article", "entry void");
    var h = el("div", "entry-head");
    h.appendChild(el("strong", "", "#" + e.seq + " Void of entry " + e.target));
    h.appendChild(chip("void", "grey"));
    card.appendChild(h);
    card.appendChild(el("p", "entry-meta", "Reason: " + e.reason + " · recorded " + e.recordedAt));
    return card;
  }

  function saleCard(e) {
    var s = e.sale, st = e.status;
    var card = el("article", "entry" + (st.state !== "effective" ? " gone" : ""));
    var h = el("div", "entry-head");
    h.appendChild(el("strong", "", "#" + e.seq + " · Invoice " + s.invoiceNo));
    var chips = el("span", "chips");
    if (st.state === "effective") chips.appendChild(chip("counts", "green"));
    else chips.appendChild(chip(st.state + " by #" + st.by, "red"));
    if (s.supersedes) chips.appendChild(chip("corrects #" + s.supersedes, "amber"));
    if (e.lateDays > 0) chips.appendChild(chip("entered " + e.lateDays + " day" + (e.lateDays === 1 ? "" : "s") + " after the invoice", "amber"));
    h.appendChild(chips);
    card.appendChild(h);
    var dl = el("dl", "facts");
    function fact(k, v) { dl.appendChild(el("dt", "", k)); dl.appendChild(el("dd", "", v)); }
    fact("Invoice date", s.invoiceDate);
    fact("Buyer", s.buyerName + " · " + s.category + " " + s.idNumber);
    fact("Medicines", s.lines.map(function (l) { return l.generic + " × " + l.qty + (l.treatment === "promo" ? " (promo)" : ""); }).join(", "));
    fact("Amount due", peso(s.due));
    fact("Discount", peso(s.discount) + (s.supplier ? " (supplier bears " + peso(s.supplier) + ")" : ""));
    fact("Recorded", e.recordedAt);
    card.appendChild(dl);

    var acts = el("div", "acts");
    var slipBtn = el("button", "btn ghost small", "Slip");
    slipBtn.type = "button";
    slipBtn.addEventListener("click", function () { api("GET", "api/slip?seq=" + e.seq).then(drawSlip, fail); });
    acts.appendChild(slipBtn);
    if (st.state === "effective") {
      var fix = el("button", "btn ghost small", "Correct");
      fix.type = "button";
      fix.addEventListener("click", function () { startCorrection(e); });
      acts.appendChild(fix);
      var v = el("button", "btn ghost small danger", "Void");
      v.type = "button";
      v.addEventListener("click", function () { voidForm(card, e); v.disabled = true; });
      acts.appendChild(v);
    }
    card.appendChild(acts);
    return card;
  }

  function voidForm(card, e) {
    var f = el("div", "voidform");
    var input = el("input");
    input.type = "text";
    input.id = "void-" + e.seq;
    input.maxLength = 300;
    input.placeholder = "e.g. sale cancelled, medicine returned";
    f.appendChild(field("Why is entry " + e.seq + " voided? The reason stays on the register.", input));
    var go = el("button", "btn primary small", "Void entry " + e.seq);
    go.type = "button";
    go.addEventListener("click", function () {
      api("POST", "api/void", { target: e.seq, reason: input.value }).then(function () {
        flash("Entry " + e.seq + " voided. It stays on the register, marked voided.", "ok");
        return load();
      }, fail);
    });
    f.appendChild(go);
    card.appendChild(f);
    input.focus();
  }

  byId("verify").addEventListener("click", function () {
    api("GET", "api/verify").then(function (c) {
      var out = byId("verify-out");
      out.hidden = false;
      out.className = "verify " + (c.ok ? "ok" : "bad");
      out.textContent = c.ok ? "The hash chain checks out: " + c.message + "." : "The hash chain is broken. " + c.message + ".";
    }, fail);
  });

  /* ---------- schedule ---------- */
  ["y-year", "y-month"].forEach(function (id) { byId(id).addEventListener("change", loadSchedule); });
  var MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

  function loadSchedule() {
    var y = byId("y-year").value, m = byId("y-month").value;
    byId("csv-link").href = "api/register.csv?year=" + encodeURIComponent(y) + (m ? "&month=" + m : "");
    api("GET", "api/schedule?year=" + encodeURIComponent(y)).then(drawSchedule, fail);
  }

  function drawSchedule(sch) {
    var box = byId("schedule-body");
    clear(box);
    var t = el("table", "breakdown sched");
    var head = el("thead"), hr = el("tr");
    var cols = ["Month", "SC sales", "SC discount", "PWD sales", "PWD discount", "VAT exempted", "Supplier share", "Deductible", "Notes"];
    cols.forEach(function (c, i) { var th = el("th", i > 0 && i < 8 ? "num" : "", c); th.scope = "col"; hr.appendChild(th); });
    head.appendChild(hr);
    t.appendChild(head);
    var tb = el("tbody");
    function line(label, m, cls) {
      var tr = el("tr", cls || "");
      if (cls === "zero") {
        var th0 = el("th", "", label); th0.scope = "row"; tr.appendChild(th0);
        var td0 = el("td", "none", "No SC/PWD sales recorded on this register for this month");
        td0.colSpan = cols.length - 1;
        tr.appendChild(td0);
        tb.appendChild(tr);
        return;
      }
      var notes = [];
      if (m.late) notes.push(m.late + " recorded late");
      if (m.withdrawn) notes.push(m.withdrawn + " voided/superseded");
      if (m.all.promoLines) notes.push(m.all.promoLines + " at promo price");
      var vals = [label, m.sc.sales, peso(m.sc.discount), m.pwd.sales, peso(m.pwd.discount), peso(m.all.vat), peso(m.all.supplier), peso(m.all.deduction), notes.join("; ") || "—"];
      vals.forEach(function (v, i) {
        var td = el(i === 0 ? "th" : "td", i > 0 && i < 8 ? "num" : "", v);
        if (i === 0) td.scope = "row";
        td.setAttribute("data-label", cols[i]);
        tr.appendChild(td);
      });
      tb.appendChild(tr);
    }
    sch.months.forEach(function (m, i) { line(MONTHS[i], m, m.all.sales || m.withdrawn || m.all.promoLines ? "" : "zero"); });
    line("Year " + sch.year, sch.total, "total");
    t.appendChild(tb);
    var wrap = el("div", "tablewrap");
    wrap.tabIndex = 0;
    wrap.setAttribute("role", "region");
    wrap.setAttribute("aria-label", "Deduction schedule for " + sch.year);
    wrap.appendChild(t);
    box.appendChild(wrap);
    if (!sch.total.all.sales) box.appendChild(el("p", "empty", "No SC/PWD sales with an invoice date in " + sch.year + " are on this register. That means none were recorded here, not that none were made."));
  }

  /* ---------- settings ---------- */
  function fillSettings() {
    var s = state.settings, r = s.rules;
    var size = byId("g-size");
    if (size.options.length === 1) state.taxpayerSizes.forEach(function (t) { var o = el("option", "", t.label); o.value = t.code; size.appendChild(o); });
    byId("g-pharmacy").value = s.pharmacy; byId("g-tin").value = s.tin; byId("g-address").value = s.address;
    byId("g-pharmacist").value = s.pharmacist; byId("g-prc").value = s.prcLicence; size.value = s.taxpayerSize;
    byId("g-einv").checked = s.eInvoicePermit; byId("g-vatreg").checked = r.vatRegistered;
    byId("g-vat").value = String(r.vatBP / 100); byId("g-disc").value = String(r.discountBP / 100);
    byId("g-bsc").checked = r.bookletSC; byId("g-bpwd").checked = r.bookletPWD;
  }
  byId("settings-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("PUT", "api/settings", {
      pharmacy: byId("g-pharmacy").value, tin: byId("g-tin").value, address: byId("g-address").value,
      pharmacist: byId("g-pharmacist").value, prcLicence: byId("g-prc").value, taxpayerSize: byId("g-size").value,
      eInvoicePermit: byId("g-einv").checked, vatRegistered: byId("g-vatreg").checked,
      vatPct: byId("g-vat").value, discountPct: byId("g-disc").value, bookletSC: byId("g-bsc").checked, bookletPWD: byId("g-bpwd").checked
    }).then(function () { flash("Settings saved. They apply to sales recorded from now on.", "ok"); return load(); }, fail);
  });

  var RULES = [
    ["Order of operations", "On a VAT-registered drugstore's VAT-inclusive price, take the VAT out first, then 20% off what is left: ₱1,120 less ₱120 VAT = ₱1,000, less ₱200 = ₱800. A drugstore not registered for VAT takes 20% off the shelf price: ₱1,120 less ₱224 = ₱896.", "BIR RR 5-2017 worked examples", "rr52017"],
    ["Who gets it", "Senior citizens under RA 9994 s.4(a); persons with disability under RA 10754. One 20% per purchase: a buyer who is both does not get two.", "RA 9994; RA 10754", "ra9994"],
    ["Medicines already VAT-exempt", "Some medicines for diabetes, high cholesterol, hypertension, cancer, mental illness, tuberculosis and kidney disease are exempt from VAT by law, on a list the FDA and BIR update. There is no VAT in their price to take out, so the 20% comes off the shelf price. This till does not hold the list: tick the medicine yourself.", "RA 11534 s.12; BIR circulars on the list", "vatexempt"],
    ["No stacking", "If a medicine is on promotion, the buyer gets the promo or the 20%, whichever leaves less to pay, never both. This till then records the line as a regular sale at the promo price with nothing to deduct. That treatment is this tool's reading: check it with your accountant.", "Supreme Court, 14 October 2026 (secondary source)", "nostack"],
    ["Booklet and ID", "Seniors no longer need a purchase booklet for the medicine discount and may show any government ID proving age. For PWD buyers no rule dropping the booklet was found, so this till requires it by default.", "DOH AO 2024-0017 (seniors); DOH AO 2017-0008 (PWD, not settled)", "booklet"],
    ["Prescription", "A prescription medicine needs the prescription; the till records the doctor, PRC licence number and date. Over-the-counter medicines do not.", "DOH AO 2024-0017 and FDA Circular 2025-005, as a secondary guide summarises them; the circular itself was not read", "guide"],
    ["What you may deduct", "The discount is deducted from gross income, and needs the buyer's name, ID number, gross price, discount, date and invoice number for each sale. Where a supplier shares the discount, only your own share is deductible.", "RR 5-2017; RR 7-2026 (13 October 2026)", "rr72026"]
  ];
  function drawRules() {
    var box = byId("rules-list");
    if (box.childNodes.length) return;
    RULES.forEach(function (r) {
      var d = el("div", "rule");
      d.appendChild(el("h4", "", r[0]));
      d.appendChild(el("p", "", r[1]));
      var src = el("p", "src");
      src.appendChild(document.createTextNode("Source: " + r[2] + " · "));
      var a = el("a", "", "read it");
      a.href = state.sources[r[3]];
      a.rel = "noreferrer";
      src.appendChild(a);
      d.appendChild(src);
      box.appendChild(d);
    });
  }

  load().then(function () { resetForm(); }, fail);
})();
