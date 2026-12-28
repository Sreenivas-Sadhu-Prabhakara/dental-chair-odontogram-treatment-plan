/* Dental Chair — the local interface.
 *
 * Every rule lives in the Go package behind /api: tooth validity, surfaces,
 * totals, bill checks, lab stages and the board. This file sends what the user
 * typed and draws the answers. It is built with createElement and textContent,
 * never innerHTML, so a typed name goes into the page as text. */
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
  function val(id) { return byId(id).value.trim(); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
    if (message) box.scrollIntoView({ block: "nearest" });
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) {
          var err = new Error((payload && payload.error) || ("the tool returned " + response.status));
          err.payload = payload;
          err.status = response.status;
          throw err;
        }
        return payload;
      });
    });
  }

  /* Today is taken when the entry is made, not when the page was opened. */
  function todayLocal() {
    var d = new Date();
    function two(n) { return (n < 10 ? "0" : "") + n; }
    return d.getFullYear() + "-" + two(d.getMonth() + 1) + "-" + two(d.getDate());
  }
  function dateOrToday(id) { return val(id) || todayLocal(); }

  /* Amounts go to the server as typed text turned into minor units here only
     by string handling, never through a float. */
  function toMinor(raw) {
    var s = String(raw).replace(/[₹₱,\s]/g, "");
    var m = /^(\d{0,12})(?:\.(\d{1,2}))?$/.exec(s);
    if (!s || !m) throw new Error("\"" + raw + "\" is not an amount: digits, at most two decimals");
    var frac = (m[2] || "").padEnd(2, "0");
    return parseInt(m[1] || "0", 10) * 100 + parseInt(frac, 10);
  }

  function post(entry, confirm) {
    return api("POST", "/api/entry", { entry: entry, confirm: !!confirm });
  }
  function afterSave(result, okText) {
    if (result.warnings && result.warnings.length) {
      flash(okText + " Check: " + result.warnings.join(" "), "bad");
    } else {
      flash(okText, "ok");
    }
  }

  /* ---------- state ---------- */

  var state = null;
  var summary = null;
  var primary = false;
  var tooth = null; // selected FDI number, 0 for whole mouth, null for none
  var correcting = { finding: 0, plan: 0, lab: 0, patient: 0 };

  function patientId() { var v = byId("patient").value; return v ? parseInt(v, 10) : 0; }

  function loadState() {
    return api("GET", "/api/state").then(function (s) {
      state = s;
      drawState();
      return s;
    });
  }

  function drawState() {
    byId("data-file").textContent = state.dataFile;
    byId("data-file-full").textContent = state.dataFile;
    var alarm = byId("chain-alarm");
    var problems = [];
    if (!state.verify.ok) problems.push("The record has been altered outside this tool: " + state.verify.reason + ". Restore the data file from your backup.");
    state.anomalies.forEach(function (a) { problems.push("Could not make sense of " + a + "."); });
    alarm.textContent = problems.join(" ");
    alarm.hidden = problems.length === 0;

    var select = byId("patient");
    var keep = select.value;
    while (select.options.length > 1) select.remove(1);
    state.patients.forEach(function (p) {
      var o = el("option", null, p.label + " · " + p.name + (p.birthYear ? " · b. " + p.birthYear : "") + (p.fileNo ? " · file " + p.fileNo : ""));
      o.value = String(p.id);
      select.appendChild(o);
    });
    select.value = keep;
    if (select.value !== keep) select.value = "";

    var cond = byId("f-condition");
    if (!cond.options.length) {
      var blank = el("option", null, "Choose");
      blank.value = "";
      cond.appendChild(blank);
      Object.keys(state.conditions).forEach(function (k) {
        var o = el("option", null, state.conditions[k]);
        o.value = k;
        cond.appendChild(o);
      });
    }

    var pick = byId("p-fee-pick");
    while (pick.options.length > 1) pick.remove(1);
    state.fees.forEach(function (f) {
      var o = el("option", null, f.code + " · " + f.name + " · " + money(f.currency, f.feeMinor));
      o.value = f.code;
      pick.appendChild(o);
    });

    byId("p-cur").textContent = state.settings.currency;
    byId("fee-cur").textContent = state.settings.currency;
    byId("s-clinic").value = state.settings.clinic || "";
    byId("s-currency").value = state.settings.currency;
    byId("s-wait").value = state.settings.waitDays;
    drawPatients();
    drawFees();
    drawVerify();
  }

  /* Display only; every total is worked out in Go. */
  function money(currency, minor) {
    var whole = String(Math.floor(minor / 100));
    var frac = String(minor % 100).padStart(2, "0");
    var out;
    if (currency === "INR" && whole.length > 3) {
      var last = whole.slice(-3), rest = whole.slice(0, -3);
      out = rest.replace(/\B(?=(\d{2})+(?!\d))/g, ",") + "," + last;
    } else {
      out = whole.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    }
    return (currency === "PHP" ? "₱" : "₹") + out + "." + frac;
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
    if (name === "lab") loadBoard();
    if (name === "records") loadLog();
    if (name === "chart" || name === "plan") loadPatient();
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });

  /* ---------- patient and chart ---------- */

  byId("patient").addEventListener("change", function () {
    // Nothing typed for one patient may carry over to the next.
    tooth = null;
    ["finding", "plan", "lab"].forEach(stopCorrecting);
    ["f-surfaces", "f-note", "f-date", "p-code", "p-name", "p-fee", "p-surfaces", "p-note", "p-date",
      "l-work", "l-lab", "l-teeth", "l-material", "l-shade", "l-batch", "l-sent", "l-due", "l-note", "b-date"].forEach(function (id) { byId(id).value = ""; });
    byId("f-condition").value = "";
    byId("p-fee-pick").value = "";
    loadPatient();
  });

  function loadPatient() {
    var id = patientId();
    if (!id) {
      summary = null;
      drawPatient();
      return Promise.resolve();
    }
    return api("GET", "/api/patient?id=" + id).then(function (s) { summary = s; drawPatient(); }).catch(fail);
  }

  function drawPatient() {
    var who = byId("who-now");
    byId("chart-empty").hidden = !!summary;
    byId("lab-for").textContent = summary ? "For " + summary.patient.label + " " + summary.patient.name + "." : "Choose a patient above first.";
    if (!summary) {
      who.textContent = "No patient chosen.";
      clear(byId("odonto"));
      byId("tooth-pane").hidden = true;
      drawPlan();
      return;
    }
    var p = summary.patient;
    who.textContent = p.label + " · " + p.name + (p.birthYear ? " · born " + p.birthYear : "") + (p.phone ? " · " + p.phone : "");
    drawChart();
    drawTooth();
    drawPlan();
  }

  ["dent-perm", "dent-prim"].forEach(function (id) {
    byId(id).addEventListener("click", function () {
      primary = id === "dent-prim";
      byId("dent-perm").setAttribute("aria-pressed", primary ? "false" : "true");
      byId("dent-prim").setAttribute("aria-pressed", primary ? "true" : "false");
      drawChart();
    });
  });
  byId("whole-mouth").addEventListener("click", function () { selectTooth(0); });

  function selectTooth(fdi) {
    if (tooth !== fdi) {
      stopCorrecting("finding");
      stopCorrecting("plan");
      ["f-surfaces", "p-surfaces"].forEach(function (id) { byId(id).value = ""; });
    }
    tooth = fdi;
    drawChart();
    drawTooth();
  }

  function drawChart() {
    var host = byId("odonto");
    clear(host);
    host.classList.toggle("prim", primary);
    byId("whole-mouth").setAttribute("aria-pressed", tooth === 0 ? "true" : "false");
    if (!summary) return;
    var rows = primary ? state.primary : state.permanent;
    var sides = [["Upper, patient's right", "Upper, patient's left"], ["Lower, patient's right", "Lower, patient's left"]];
    rows.forEach(function (row, r) {
      var arch = el("div", "arch " + (r === 0 ? "upper" : "lower"));
      var half = row.length / 2;
      [row.slice(0, half), row.slice(half)].forEach(function (teeth, side) {
        var quad = el("div", "quad q" + side);
        quad.appendChild(el("span", "qlabel", sides[r][side]));
        var strip = el("div", "strip");
        teeth.forEach(function (t) { strip.appendChild(toothButton(t)); });
        quad.appendChild(strip);
        arch.appendChild(quad);
      });
      host.appendChild(arch);
    });
  }

  function toothButton(t) {
    var st = summary.teeth[String(t.fdi)] || {};
    var b = el("button", "tooth" + (st.missing ? " missing" : "") + (tooth === t.fdi ? " sel" : ""));
    b.type = "button";
    b.setAttribute("aria-pressed", tooth === t.fdi ? "true" : "false");
    var parts = [t.fdi + ", Universal " + t.universal + ", " + t.name];
    if (st.missing) parts.push("recorded missing");
    if (st.findings) parts.push(st.findings + " finding" + (st.findings > 1 ? "s" : ""));
    if (st.planned) parts.push(st.planned + " planned");
    if (st.done) parts.push(st.done + " done");
    b.setAttribute("aria-label", parts.join(", "));
    b.title = parts.join(", ");
    b.appendChild(el("span", "fdi", t.fdi));
    b.appendChild(el("span", "uni", t.universal));
    var marks = el("span", "marks");
    if (st.missing) marks.appendChild(el("span", "mk x", "✕"));
    if (st.findings) marks.appendChild(el("span", "mk f", "F"));
    if (st.planned) marks.appendChild(el("span", "mk p", "P"));
    if (st.done) marks.appendChild(el("span", "mk d", "D"));
    b.appendChild(marks);
    b.addEventListener("click", function () { selectTooth(t.fdi); });
    return b;
  }

  function toothLabel(fdi) {
    if (fdi === 0) return "Whole mouth / not one tooth";
    var info = null;
    state.permanent.concat(state.primary).forEach(function (row) { row.forEach(function (t) { if (t.fdi === fdi) info = t; }); });
    return info ? fdi + " (Universal " + info.universal + "), " + info.name : String(fdi);
  }

  function drawTooth() {
    var pane = byId("tooth-pane");
    pane.hidden = !summary || tooth === null;
    if (pane.hidden) return;
    byId("tooth-title").textContent = "Tooth " + toothLabel(tooth) + " — " + summary.patient.label + " " + summary.patient.name;
    byId("finding-form").hidden = tooth === 0;
    var list = byId("tooth-history");
    clear(list);
    var lines = summary.history.filter(function (h) { return (h.tooth || 0) === tooth; });
    if (!lines.length) list.appendChild(el("li", "empty", "Nothing recorded on this tooth yet."));
    lines.forEach(function (h) {
      var li = el("li", h.struck ? "struck" : "");
      li.appendChild(el("span", "when", h.date + " · #" + h.seq));
      li.appendChild(el("span", "what", h.text));
      if (h.mark) li.appendChild(el("span", "basis", h.mark));
      if (!h.struck && h.text.indexOf("Finding:") === 0) li.appendChild(smallButton("Correct", function () { startCorrectFinding(h.seq); }));
      list.appendChild(li);
    });
  }

  function smallButton(text, onClick, extra) {
    var b = el("button", "small" + (extra ? " " + extra : ""), text);
    b.type = "button";
    b.addEventListener("click", onClick);
    return b;
  }

  function stopCorrecting(form) {
    correcting[form] = 0;
    var prefix = { finding: "f", plan: "p", lab: "l", patient: "pt" }[form];
    byId(form + "-correcting").hidden = true;
    byId(prefix + "-reason-field").hidden = true;
    byId(prefix + "-reason").value = "";
    var stop = document.querySelector("[data-cancel-correct=" + form + "]");
    if (stop) stop.hidden = true;
    if (form === "patient") {
      byId("patient-form-title").textContent = "Register a patient";
      ["pt-name", "pt-year", "pt-phone", "pt-file"].forEach(function (id) { byId(id).value = ""; });
      clear(byId("lookalikes"));
    }
  }
  function startCorrecting(form, seq) {
    correcting[form] = seq;
    var prefix = { finding: "f", plan: "p", lab: "l", patient: "pt" }[form];
    var note = byId(form + "-correcting");
    note.textContent = "Correcting entry #" + seq + ". The original stays in the record, marked corrected.";
    note.hidden = false;
    byId(prefix + "-reason-field").hidden = false;
    document.querySelector("[data-cancel-correct=" + form + "]").hidden = false;
  }
  Array.prototype.forEach.call(document.querySelectorAll("[data-cancel-correct]"), function (b) {
    b.addEventListener("click", function () { stopCorrecting(b.getAttribute("data-cancel-correct")); });
  });

  function startCorrectFinding(seq) {
    api("GET", "/api/log").then(function (log) {
      var e = effective(log, seq);
      byId("f-condition").value = e.condition || "";
      byId("f-surfaces").value = e.surfaces || "";
      byId("f-date").value = e.eventDate || "";
      byId("f-note").value = e.note || "";
      startCorrecting("finding", seq);
      byId("f-condition").focus();
    }).catch(fail);
  }

  /* The latest content of an entry: the original or its newest correction. */
  function effective(log, seq) {
    var latest = null;
    log.entries.forEach(function (e) {
      if (e.seq === seq || e.corrects === seq) {
        if (!latest || e.seq > latest.seq) latest = e;
      }
    });
    return latest || {};
  }

  byId("finding-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    if (!summary || tooth === null) return;
    var entry = { kind: "finding", patient: summary.patient.id, tooth: tooth, condition: byId("f-condition").value,
      surfaces: val("f-surfaces"), eventDate: dateOrToday("f-date"), note: val("f-note") };
    if (correcting.finding) { entry.corrects = correcting.finding; entry.reason = val("f-reason"); }
    post(entry).then(function (r) {
      afterSave(r, correcting.finding ? "Finding corrected." : "Finding recorded on " + toothLabel(tooth) + ".");
      stopCorrecting("finding");
      ["f-surfaces", "f-note", "f-date"].forEach(function (id) { byId(id).value = ""; });
      byId("f-condition").value = "";
      return loadPatient();
    }).catch(fail);
  });

  byId("p-fee-pick").addEventListener("change", function () {
    var code = byId("p-fee-pick").value;
    state.fees.forEach(function (f) {
      if (f.code === code) {
        byId("p-code").value = f.code;
        byId("p-name").value = f.name;
        byId("p-fee").value = (f.feeMinor / 100).toFixed(2);
        byId("p-cur").textContent = f.currency;
      }
    });
    if (!code) byId("p-cur").textContent = state.settings.currency;
  });

  byId("plan-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    if (!summary || tooth === null) return;
    var fee;
    try { fee = toMinor(val("p-fee")); } catch (e) { fail(e); return; }
    var entry = { kind: "plan", patient: summary.patient.id, tooth: tooth, code: val("p-code"), name: val("p-name"),
      feeMinor: fee, currency: byId("p-cur").textContent, surfaces: val("p-surfaces"), eventDate: dateOrToday("p-date"), note: val("p-note") };
    if (correcting.plan) { entry.corrects = correcting.plan; entry.reason = val("p-reason"); }
    post(entry).then(function (r) {
      afterSave(r, correcting.plan ? "Plan item corrected." : "Added to the plan.");
      stopCorrecting("plan");
      ["p-code", "p-name", "p-fee", "p-surfaces", "p-note", "p-date"].forEach(function (id) { byId(id).value = ""; });
      byId("p-fee-pick").value = "";
      byId("p-cur").textContent = state.settings.currency;
      return loadPatient();
    }).catch(fail);
  });

  function startCorrectPlan(item) {
    show("chart");
    selectTooth(item.tooth || 0);
    byId("p-code").value = item.code;
    byId("p-name").value = item.name;
    byId("p-fee").value = (item.feeMinor / 100).toFixed(2);
    byId("p-cur").textContent = item.currency;
    byId("p-surfaces").value = item.surfaces || "";
    byId("p-date").value = item.plannedOn;
    byId("p-note").value = item.note || "";
    startCorrecting("plan", item.id);
    byId("p-code").focus();
  }


  /* ---------- plan & bills ---------- */

  function count(host, label, value, tone) {
    var c = el("div", "c" + (tone ? " " + tone : ""));
    c.appendChild(el("div", "n", value));
    c.appendChild(el("div", "l", label));
    host.appendChild(c);
  }

  var uid = 0;
  function labelled(labelText, input) {
    var id = "x" + (++uid);
    input.id = id;
    var wrap = el("span", "mini");
    var lab = el("label", null, labelText);
    lab.htmlFor = id;
    wrap.appendChild(lab);
    wrap.appendChild(input);
    return wrap;
  }
  function input(type, placeholder) {
    var i = el("input");
    i.type = type;
    if (placeholder) i.placeholder = placeholder;
    i.autocomplete = "off";
    return i;
  }

  function drawPlan() {
    var counts = byId("plan-counts"), list = byId("plan-list");
    clear(counts);
    clear(list);
    clear(byId("bill-list"));
    byId("mixed-warn").hidden = !(summary && summary.mixedCurrency);
    var items = summary ? summary.plan : [];
    byId("plan-empty").hidden = items.length > 0;
    byId("plan-empty").textContent = summary ? "Nothing planned for this patient yet. Plan procedures from the Chart." : "Choose a patient above.";
    if (summary) {
      count(counts, "Estimate, all not cancelled", summary.estimate);
      count(counts, "Still to do", summary.toDo, "grey");
      count(counts, "Done", summary.doneText, "green");
      count(counts, "Done, not billed", summary.unbilled + (summary.unbilledCount ? " (" + summary.unbilledCount + ")" : ""), summary.unbilledCount ? "amber" : "");
      count(counts, "Billed", summary.billed);
    }
    items.forEach(function (it) { list.appendChild(planCard(it)); });
    drawBillForm(items);
    if (summary) {
      if (!summary.bills.length) byId("bill-list").appendChild(el("p", "empty", "No bills issued for this patient."));
      summary.bills.forEach(function (b) { byId("bill-list").appendChild(billCard(b)); });
    }
  }

  function statusText(it) {
    if (it.voided) return "voided";
    if (it.status === "done") return it.billNo ? "done " + it.doneOn + ", on bill " + it.billNo : "done " + it.doneOn + ", not billed";
    if (it.status === "cancelled") return "cancelled " + it.cancelledOn + ": " + it.reason;
    return "planned " + it.plannedOn;
  }

  function planCard(it) {
    var tone = it.voided || it.status === "cancelled" ? "grey" : it.status === "done" ? (it.billNo ? "green" : "amber") : "";
    var card = el("article", "item " + tone + (it.voided ? " struck" : ""));
    var head = el("div", "ihead");
    head.appendChild(el("span", "iname", it.code + " · " + it.name + (it.surfaces ? " (" + it.surfaces + ")" : "")));
    head.appendChild(el("span", "ifee", it.feeText));
    card.appendChild(head);
    card.appendChild(el("p", "itooth", "Tooth " + it.toothLabel));
    var st = el("p", "istatus", "#" + it.id + " · " + statusText(it));
    if (it.corrected) st.appendChild(el("span", "basis", "corrected"));
    card.appendChild(st);
    if (it.note) card.appendChild(el("p", "itooth", it.note));
    if (!it.voided && it.status === "planned") {
      var row = el("div", "iacts");
      var d = input("date");
      row.appendChild(labelled("Done on (empty = today)", d));
      row.appendChild(smallButton("Mark done", function () {
        post({ kind: "done", ref: it.id, eventDate: d.value || todayLocal() }).then(function (r) { afterSave(r, "Marked done."); return loadPatient(); }).catch(fail);
      }));
      var why = input("text", "why not");
      row.appendChild(labelled("Reason, to cancel", why));
      row.appendChild(smallButton("Cancel", function () {
        post({ kind: "cancel", ref: it.id, eventDate: todayLocal(), reason: why.value }).then(function (r) { afterSave(r, "Cancelled."); return loadPatient(); }).catch(fail);
      }, "danger"));
      row.appendChild(smallButton("Correct", function () { startCorrectPlan(it); }));
      card.appendChild(row);
    } else if (!it.voided && it.status === "done" && !it.billNo) {
      var row2 = el("div", "iacts");
      row2.appendChild(smallButton("Correct", function () { startCorrectPlan(it); }));
      card.appendChild(row2);
    }
    return card;
  }

  function drawBillForm(items) {
    var form = byId("bill-form"), ticks = byId("bill-ticks");
    clear(ticks);
    var open = items.filter(function (it) { return !it.voided && it.status === "done" && !it.billNo; });
    form.hidden = open.length === 0;
    open.forEach(function (it) {
      var li = el("li");
      var lab = el("label");
      var box = el("input");
      box.type = "checkbox";
      box.value = String(it.id);
      box.checked = true;
      lab.appendChild(box);
      lab.appendChild(el("span", null, "#" + it.id + " " + it.code + " " + it.name + " · tooth " + it.toothLabel + " · " + it.feeText));
      li.appendChild(lab);
      ticks.appendChild(li);
    });
  }

  byId("bill-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var lines = Array.prototype.map.call(byId("bill-ticks").querySelectorAll("input:checked"), function (b) { return parseInt(b.value, 10); });
    post({ kind: "bill", patient: summary.patient.id, lines: lines, eventDate: dateOrToday("b-date") }).then(function (r) {
      afterSave(r, "Bill issued for " + money(r.entry.currency, r.entry.totalMinor) + ".");
      byId("b-date").value = "";
      return loadPatient();
    }).catch(fail);
  });

  function billCard(b) {
    var card = el("article", "item" + (b.voided ? " struck grey" : ""));
    var head = el("div", "ihead");
    head.appendChild(el("span", "iname", "Bill " + b.no + " · " + b.issuedOn + (b.voided ? " · VOID: " + b.voidReason : "")));
    head.appendChild(el("span", "ifee", b.totalText));
    card.appendChild(head);
    card.appendChild(el("p", "itooth", b.items.length + " procedure" + (b.items.length === 1 ? "" : "s") + " · entry #" + b.id));
    var row = el("div", "iacts");
    row.appendChild(smallButton("Print", function () { printBill(b); }));
    if (!b.voided) {
      var why = input("text", "why");
      row.appendChild(labelled("Reason, to void", why));
      row.appendChild(smallButton("Void bill", function () {
        post({ kind: "void", ref: b.id, reason: why.value }).then(function (r) { afterSave(r, "Bill " + b.no + " voided; its procedures can be billed again."); return loadPatient(); }).catch(fail);
      }, "danger"));
    }
    card.appendChild(row);
    return card;
  }

  function printBill(b) {
    var host = byId("print-bill");
    clear(host);
    host.appendChild(el("h2", null, (state.settings.clinic || "Dental clinic") + " — statement of charges"));
    host.appendChild(el("p", null, "Bill " + b.no + " · " + b.issuedOn + (b.voided ? " · VOID" : "")));
    host.appendChild(el("p", null, "Patient " + b.patientInfo.label + " " + b.patientInfo.name + (b.patientInfo.fileNo ? " · file " + b.patientInfo.fileNo : "")));
    var t = el("table", "breakdown");
    var hr = el("tr");
    ["Tooth", "Procedure", "Done on", "Fee"].forEach(function (h, i) { var th = el("th", i === 3 ? "num" : null, h); hr.appendChild(th); });
    var thead = el("thead"); thead.appendChild(hr); t.appendChild(thead);
    var tb = el("tbody");
    b.items.forEach(function (it) {
      var tr = el("tr");
      tr.appendChild(el("td", null, it.toothLabel));
      tr.appendChild(el("td", null, it.code + " " + it.name + (it.surfaces ? " (" + it.surfaces + ")" : "")));
      tr.appendChild(el("td", null, it.doneOn));
      tr.appendChild(el("td", "num", it.feeText));
      tb.appendChild(tr);
    });
    var tot = el("tr", "total");
    tot.appendChild(el("td", null, "Total"));
    tot.appendChild(el("td"));
    tot.appendChild(el("td"));
    tot.appendChild(el("td", "num", b.totalText));
    tb.appendChild(tot);
    t.appendChild(tb);
    host.appendChild(t);
    host.appendChild(el("p", "small-print", "Tooth numbers are FDI (ISO 3950), with the Universal number in brackets. This is the clinic's own statement of charges, not a GST tax invoice and not a BIR-registered invoice or receipt. No tax is computed on it."));
    document.body.classList.add("printing");
    window.print();
    document.body.classList.remove("printing");
  }

  /* ---------- lab board ---------- */

  var stageNames = { "try-in": "Back at the clinic for try-in", returned: "Sent back to the lab", received: "Finished work received", fitted: "Fitted", cancelled: "Cancelled" };

  function loadBoard() {
    return api("GET", "/api/board").then(drawBoard).catch(fail);
  }

  function drawBoard(b) {
    var counts = byId("lab-counts"), rows = byId("lab-rows");
    clear(counts);
    clear(rows);
    count(counts, "Overdue or waiting too long", b.counts.red, "red");
    count(counts, "Needs attention soon", b.counts.amber, "amber");
    count(counts, "At the lab, in time", b.counts.green, "green");
    count(counts, "Fitted or cancelled", b.counts.grey, "grey");
    byId("lab-empty").hidden = b.total > 0;
    b.rows.forEach(function (r) { rows.appendChild(caseCard(r)); });
  }

  function caseCard(r) {
    var c = r.case;
    var card = el("article", "item case " + r.level);
    var head = el("div", "ihead");
    head.appendChild(el("span", "chip " + r.level, r.level === "red" ? "Act now" : r.level === "amber" ? "Soon" : r.level === "green" ? "In time" : "Closed"));
    head.appendChild(el("span", "iname", r.label + " · " + c.workType + " · " + r.patient));
    card.appendChild(head);
    card.appendChild(el("p", "istatus", r.status));
    var dl = el("dl", "facts");
    [["Lab", c.lab], ["Teeth (FDI)", r.teeth], ["Material", c.material || "not recorded"], ["Shade", c.shade || "not recorded"],
      ["Batch", [c.batch].concat(c.steps.filter(function (s) { return !s.voided; }).map(function (s) { return s.batch ? s.batch + " (at " + s.stage + ")" : ""; })).filter(Boolean).join(", ") || "none recorded"],
      ["Sent", c.sentOn], ["Due back", c.dueDate], ["Stage", r.stage]].forEach(function (pair) {
      var d = el("div");
      d.appendChild(el("dt", null, pair[0]));
      d.appendChild(el("dd", null, pair[1]));
      dl.appendChild(d);
    });
    card.appendChild(dl);
    if (c.steps.length) {
      var ol = el("ol", "history");
      c.steps.forEach(function (s) {
        var li = el("li", s.voided ? "struck" : "");
        li.appendChild(el("span", "when", s.date + " · #" + s.seq));
        li.appendChild(el("span", "what", (stageNames[s.stage] || s.stage) + (s.dueDate ? ", due back " + s.dueDate : "") + (s.batch ? ", batch " + s.batch : "") + (s.note ? " — " + s.note : "")));
        ol.appendChild(li);
      });
      card.appendChild(ol);
    }
    if (r.next.length) card.appendChild(stageForm(r));
    if (r.open) {
      var row = el("div", "iacts");
      row.appendChild(smallButton("Correct details", function () { startCorrectLab(c); }));
      card.appendChild(row);
    }
    return card;
  }

  function stageForm(r) {
    var box = el("details", "stage");
    box.appendChild(el("summary", null, "Record the next stage"));
    var row = el("div", "iacts");
    var sel = el("select");
    var blank = el("option", null, "Choose the stage");
    blank.value = "";
    sel.appendChild(blank);
    r.next.forEach(function (s) { var o = el("option", null, stageNames[s] || s); o.value = s; sel.appendChild(o); });
    var on = input("date"), due = input("date"), batch = input("text"), note = input("text");
    row.appendChild(labelled("Stage", sel));
    row.appendChild(labelled("On (empty = today)", on));
    row.appendChild(labelled("New due date, if sent back", due));
    row.appendChild(labelled("Batch, if received", batch));
    row.appendChild(labelled("Note, or reason if cancelled", note));
    row.appendChild(smallButton("Record", function () {
      var stage = sel.value;
      post({ kind: "lab-event", ref: r.case.id, stage: stage, eventDate: on.value || todayLocal(), dueDate: due.value,
        batch: batch.value, note: stage === "cancelled" ? "" : note.value, reason: stage === "cancelled" ? note.value : "" })
        .then(function (res) { afterSave(res, r.label + ": " + (stageNames[stage] || stage) + " recorded."); return Promise.all([loadBoard(), loadState(), loadPatient()]); })
        .catch(fail);
    }));
    box.appendChild(row);
    return box;
  }

  function startCorrectLab(c) {
    if (patientId() !== c.patient) {
      byId("patient").value = String(c.patient);
      byId("patient").dispatchEvent(new Event("change"));
    }
    byId("l-work").value = c.workType;
    byId("l-lab").value = c.lab;
    byId("l-teeth").value = (c.teeth || []).join(", ");
    byId("l-material").value = c.material;
    byId("l-shade").value = c.shade;
    byId("l-batch").value = c.batch;
    byId("l-sent").value = c.sentOn;
    byId("l-due").value = c.dueDate;
    byId("l-note").value = c.note;
    startCorrecting("lab", c.id);
    byId("l-work").focus();
  }

  byId("lab-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    if (!summary) { fail("Choose the patient this case is for, at the top of the page."); return; }
    var teeth = [];
    var raw = val("l-teeth");
    if (raw) {
      var bad = null;
      raw.split(/[\s,;]+/).forEach(function (t) {
        if (!t) return;
        if (!/^\d{2}$/.test(t)) bad = t; else teeth.push(parseInt(t, 10));
      });
      if (bad) { fail("\"" + bad + "\" is not an FDI tooth number such as 36."); return; }
    }
    var entry = { kind: "lab-case", patient: summary.patient.id, teeth: teeth, workType: val("l-work"), lab: val("l-lab"),
      material: val("l-material"), shade: val("l-shade"), batch: val("l-batch"), eventDate: dateOrToday("l-sent"), dueDate: val("l-due"), note: val("l-note") };
    if (correcting.lab) { entry.corrects = correcting.lab; entry.reason = val("l-reason"); }
    post(entry).then(function (r) {
      afterSave(r, correcting.lab ? "Lab case corrected." : "Lab case L-" + r.entry.seq + " recorded.");
      stopCorrecting("lab");
      ["l-work", "l-lab", "l-teeth", "l-material", "l-shade", "l-batch", "l-sent", "l-due", "l-note"].forEach(function (id) { byId(id).value = ""; });
      return Promise.all([loadBoard(), loadState(), loadPatient()]);
    }).catch(fail);
  });

  byId("batch-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var out = byId("batch-out");
    clear(out);
    api("GET", "/api/batch?q=" + encodeURIComponent(val("batch-q"))).then(function (res) {
      var head = res.matches.length
        ? res.matches.length + " case" + (res.matches.length === 1 ? "" : "s") + " recorded with batch " + res.query + ":"
        : "No case is recorded with batch " + res.query + ".";
      out.appendChild(el("p", "verdict-line " + (res.matches.length ? "" : "none"), head));
      hits(out, res.matches);
      if (res.lookalikes.length) {
        out.appendChild(el("p", "warnline", "Batches that look like it — check whether these are the same batch typed differently:"));
        hits(out, res.lookalikes);
      }
      if (res.unbatched) {
        out.appendChild(el("p", "warnline", res.unbatched + " of " + res.searched + " cases have no batch recorded, so no search can find them."));
      }
    }).catch(fail);
  });

  function hits(host, list) {
    var ul = el("ul", "hits");
    list.forEach(function (h) { ul.appendChild(el("li", null, h.label + " · " + h.patient + " · batch " + h.batch + " · " + h.detail + " · " + h.stage)); });
    host.appendChild(ul);
  }

  /* ---------- patients ---------- */

  function drawPatients() {
    var host = byId("patient-list");
    clear(host);
    byId("patient-empty").hidden = state.patients.length > 0;
    state.patients.forEach(function (p) {
      var row = el("div", "prow");
      var txt = el("span", "pname", p.label + " · " + p.name);
      row.appendChild(txt);
      row.appendChild(el("span", "pmeta", [p.birthYear ? "born " + p.birthYear : "", p.phone, p.fileNo ? "file " + p.fileNo : ""].filter(Boolean).join(" · ") + (p.corrected ? " · corrected" : "")));
      row.appendChild(smallButton("Open chart", function () {
        byId("patient").value = String(p.id);
        byId("patient").dispatchEvent(new Event("change"));
        show("chart");
      }));
      row.appendChild(smallButton("Correct details", function () {
        byId("pt-name").value = p.name;
        byId("pt-year").value = p.birthYear || "";
        byId("pt-phone").value = p.phone || "";
        byId("pt-file").value = p.fileNo || "";
        byId("patient-form-title").textContent = "Correct " + p.label;
        startCorrecting("patient", p.id);
        byId("pt-name").focus();
      }));
      host.appendChild(row);
    });
  }

  function savePatient(confirm) {
    var entry = { kind: "patient", name: val("pt-name"), birthYear: parseInt(val("pt-year") || "0", 10) || 0, phone: val("pt-phone"), fileNo: val("pt-file") };
    if (correcting.patient) { entry.corrects = correcting.patient; entry.reason = val("pt-reason"); }
    clear(byId("lookalikes"));
    return post(entry, confirm).then(function (r) {
      afterSave(r, correcting.patient ? "Patient details corrected." : "Registered as P-" + r.entry.seq + ".");
      var id = correcting.patient || r.entry.seq;
      stopCorrecting("patient");
      return loadState().then(function () {
        byId("patient").value = String(id);
        byId("patient").dispatchEvent(new Event("change"));
      });
    }).catch(function (err) {
      if (err.status !== 409) { fail(err); return; }
      var box = byId("lookalikes");
      box.appendChild(el("p", "warnline", "Already registered? These look like the same person:"));
      var ul = el("ul", "hits");
      err.payload.similar.forEach(function (p) { ul.appendChild(el("li", null, p.label + " · " + p.name + (p.birthYear ? " · born " + p.birthYear : "") + (p.phone ? " · " + p.phone : ""))); });
      box.appendChild(ul);
      box.appendChild(smallButton("This is a different person: register anyway", function () { savePatient(true); }));
      flash("Not registered yet: check the look-alike patients listed under the form.", "bad");
    });
  }
  byId("patient-form").addEventListener("submit", function (ev) { ev.preventDefault(); savePatient(false); });

  /* ---------- fees ---------- */

  function drawFees() {
    var host = byId("fee-list");
    clear(host);
    byId("fee-empty").hidden = state.fees.length > 0;
    state.fees.forEach(function (f) {
      var row = el("div", "prow");
      row.appendChild(el("span", "pname", f.code + " · " + f.name));
      row.appendChild(el("span", "pmeta", money(f.currency, f.feeMinor) + " · set " + f.setOn + " · entry #" + f.id));
      host.appendChild(row);
    });
  }

  byId("fee-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var fee;
    try { fee = toMinor(val("fee-amount")); } catch (e) { fail(e); return; }
    post({ kind: "fee", code: val("fee-code"), name: val("fee-name"), feeMinor: fee, currency: state.settings.currency }).then(function (r) {
      afterSave(r, "Price for " + r.entry.code + " set to " + money(r.entry.currency, r.entry.feeMinor) + ".");
      ["fee-code", "fee-name", "fee-amount"].forEach(function (id) { byId(id).value = ""; });
      return loadState();
    }).catch(fail);
  });

  /* ---------- record & settings ---------- */

  function drawVerify() {
    var host = byId("verify-out");
    clear(host);
    var v = state.verify;
    var box = el("div", "verdict " + (v.ok ? "yes" : "no"));
    box.appendChild(el("p", "k", "Chain check, " + v.entries + " entries"));
    box.appendChild(el("p", "v", v.ok ? "Every entry holds together" : "Broken at entry " + v.breakAtSeq + " (position " + (v.breakAtIndex + 1) + " in the file)"));
    box.appendChild(el("p", "sub", v.ok ? "Head hash " + v.headHash : v.reason));
    host.appendChild(box);
  }

  byId("settings-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("PUT", "/api/settings", { clinic: val("s-clinic"), currency: byId("s-currency").value, waitDays: parseInt(val("s-wait"), 10) || 0 })
      .then(function (s) { state = s; drawState(); flash("Settings saved.", "ok"); }).catch(fail);
  });

  byId("void-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    post({ kind: "void", ref: parseInt(val("v-seq"), 10) || 0, reason: val("v-reason") }).then(function (r) {
      afterSave(r, "Entry " + r.entry.ref + " voided.");
      byId("v-seq").value = "";
      byId("v-reason").value = "";
      return Promise.all([loadState(), loadLog(), loadPatient()]);
    }).catch(fail);
  });

  function describe(e) {
    var bits = [e.kind];
    if (e.patient) bits.push("P-" + e.patient);
    if (e.name) bits.push(e.name);
    if (e.tooth) bits.push("tooth " + e.tooth + (e.surfaces ? " " + e.surfaces : ""));
    if (e.condition) bits.push(e.condition);
    if (e.code) bits.push(e.code);
    if (e.currency && (e.kind === "plan" || e.kind === "fee")) bits.push(money(e.currency, e.feeMinor || 0));
    if (e.kind === "bill") bits.push("items " + (e.lines || []).join(", ") + ", " + money(e.currency, e.totalMinor || 0));
    if (e.workType) bits.push(e.workType + " at " + e.lab);
    if (e.stage) bits.push(e.stage + " of L-" + e.ref);
    if (e.kind === "done" || e.kind === "cancel") bits.push("item " + e.ref);
    if (e.kind === "void") bits.push("cancels entry " + e.ref);
    if (e.corrects) bits.push("corrects entry " + e.corrects);
    if (e.reason) bits.push("reason: " + e.reason);
    return bits.join(" · ");
  }

  function loadLog() {
    return api("GET", "/api/log").then(function (log) {
      var host = byId("log-list");
      clear(host);
      if (!log.entries.length) host.appendChild(el("p", "empty", "The record is empty."));
      log.entries.forEach(function (e) {
        var voided = log.voided[String(e.seq)];
        var row = el("div", "lrow" + (voided ? " struck" : ""));
        row.appendChild(el("span", "when", "#" + e.seq + " · recorded " + e.recordedAt.replace("T", " ").replace("Z", " UTC") + (e.eventDate ? " · happened " + e.eventDate : "")));
        row.appendChild(el("span", "what", describe(e) + (voided ? " · voided by #" + voided : "")));
        host.appendChild(row);
      });
    }).catch(fail);
  }

  /* ---------- start ---------- */

  loadState().then(loadPatient).catch(fail);
})();
