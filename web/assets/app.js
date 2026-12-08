/* UPI / GCash statement categorizer — the local interface.
   Plain DOM, no framework, no network beyond this machine's own /api.
   Every amount arrives as a whole number of paise or centavos and is only
   ever split with integer arithmetic for display: no amount in this file
   passes through a floating-point calculation. */
(function () {
  "use strict";

  var state = null;
  var editingRule = 0;
  var editingCategory = "";

  // ---------- little helpers ----------

  function $(id) { return document.getElementById(id); }

  function el(tag, attrs, kids) {
    var node = document.createElement(tag);
    if (attrs) {
      Object.keys(attrs).forEach(function (key) {
        if (key === "text") { node.textContent = attrs[key]; }
        else if (key === "class") { node.className = attrs[key]; }
        else if (attrs[key] !== null && attrs[key] !== undefined) { node.setAttribute(key, attrs[key]); }
      });
    }
    (kids || []).forEach(function (kid) { if (kid) { node.appendChild(kid); } });
    return node;
  }

  function clear(node) { while (node.firstChild) { node.removeChild(node.firstChild); } }

  function symbol() {
    return state && state.settings && state.settings.currency === "PHP" ? "₱" : "₹";
  }

  // group puts the separators a reader expects: lakh grouping for rupees
  // (1,23,456) and thousands for pesos (123,456).
  function group(digits) {
    var indian = !state || !state.settings || state.settings.currency !== "PHP";
    if (digits.length <= 3) { return digits; }
    var head = digits.slice(0, digits.length - 3), tail = digits.slice(digits.length - 3);
    var out = [], size = indian ? 2 : 3;
    while (head.length > size) { out.unshift(head.slice(head.length - size)); head = head.slice(0, head.length - size); }
    if (head) { out.unshift(head); }
    return out.join(",") + "," + tail;
  }

  // money renders whole minor units. Integer division and remainder only.
  function money(minor) {
    var sign = minor < 0 ? "-" : "";
    var value = minor < 0 ? -minor : minor;
    var whole = Math.floor(value / 100), frac = value % 100;
    return sign + symbol() + group(String(whole)) + "." + (frac < 10 ? "0" : "") + frac;
  }

  function flash(message, level) {
    var box = $("flash");
    box.textContent = message;
    box.setAttribute("data-level", level || "");
    box.hidden = !message;
  }

  function periodQuery() {
    var from = $("from").value, to = $("to").value;
    var parts = [];
    if (from) { parts.push("from=" + encodeURIComponent(from)); }
    if (to) { parts.push("to=" + encodeURIComponent(to)); }
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body, isText) {
    var options = { method: method, headers: {} };
    if (body !== undefined && body !== null) {
      options.body = isText ? body : JSON.stringify(body);
      options.headers["Content-Type"] = isText ? "text/csv" : "application/json";
    }
    return fetch(path, options).then(function (response) {
      return response.text().then(function (text) {
        var payload = null;
        if (text) { try { payload = JSON.parse(text); } catch (e) { payload = null; } }
        if (!response.ok) {
          var message = payload && payload.error ? payload.error : "the tool returned " + response.status;
          var failure = new Error(message);
          failure.payload = payload;
          throw failure;
        }
        return payload;
      });
    });
  }

  // ---------- loading and painting ----------

  function load() {
    return api("GET", "api/state" + periodQuery()).then(function (next) {
      state = next;
      if (!$("from").value) { $("from").value = state.from || ""; }
      if (!$("to").value) { $("to").value = state.to || ""; }
      paint();
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  function paint() {
    $("data-file").textContent = state.dataFile;
    paintCounts();
    paintHeads();
    paintReview();
    paintTransactions();
    paintRules();
    paintCategories();
    paintLearned();
    paintSettings();
    var query = periodQuery();
    ["dl-journal:api/journal.csv", "dl-txns:api/transactions.csv", "dl-summary:api/summary.csv"].forEach(function (pair) {
      var bits = pair.split(":");
      $(bits[0]).setAttribute("href", bits[1] + query);
    });
  }

  function tile(label, value, sub, tone) {
    return el("div", { class: "c " + (tone || "") }, [
      el("div", { class: "l", text: label }),
      el("div", { class: "n", text: value }),
      sub ? el("div", { class: "s", text: sub }) : null
    ]);
  }

  function paintCounts() {
    var s = state.summary, box = $("counts");
    clear(box);
    $("books-empty").hidden = s.transactions > 0;
    $("review-count").textContent = s.needsReview ? "(" + s.needsReview + ")" : "";
    if (!s.transactions) { $("profit-note").textContent = ""; return; }
    box.appendChild(tile("Money in", money(s.totalIn), s.transactions + " lines in the period", "green"));
    box.appendChild(tile("Money out", money(s.totalOut), "", "red"));
    box.appendChild(tile("Income heads", money(s.income), "", "grey"));
    box.appendChild(tile("Expense heads", money(s.expense), "", "grey"));
    box.appendChild(tile("Income less expense", money(s.profit), "before anything uncategorised", s.profit < 0 ? "amber" : "green"));
    box.appendChild(tile("Still to review", String(s.needsReview),
      money(s.unassignedIn) + " in, " + money(s.unassignedOut) + " out with no head",
      s.needsReview ? "amber" : "green"));
    $("profit-note").textContent = s.needsReview
      ? "Income less expense counts only the lines that have a head. " + s.needsReview +
        " line(s) do not yet, so this figure is not your profit until they do."
      : "Every line in the period has a head. Income less expense here still ignores anything your accountant adds outside the bank account — stock on hand, depreciation, cash sales that never reached the bank.";
  }

  function paintHeads() {
    var body = $("heads-table").tBodies[0];
    clear(body);
    var kinds = {};
    (state.kinds || []).forEach(function (k) { kinds[k.code] = k.label; });
    var lastKind = null;
    state.summary.heads.forEach(function (head) {
      if (head.kind !== lastKind) {
        lastKind = head.kind;
        body.appendChild(el("tr", { class: "kindrow" }, [el("td", { colspan: "5", text: kinds[head.kind] || head.kind })]));
      }
      body.appendChild(el("tr", null, [
        el("td", { text: head.category }),
        el("td", { class: "num", text: head.in ? money(head.in) : "" }),
        el("td", { class: "num", text: head.out ? money(head.out) : "" }),
        el("td", { class: "num" + (head.net < 0 ? " neg" : ""), text: money(head.net) }),
        el("td", { class: "num", text: String(head.count) })
      ]));
    });
    if (state.summary.unassignedIn || state.summary.unassignedOut) {
      body.appendChild(el("tr", { class: "kindrow" }, [el("td", { colspan: "5", text: "No head yet" })]));
      body.appendChild(el("tr", { class: "muted" }, [
        el("td", { text: state.suspense }),
        el("td", { class: "num", text: state.summary.unassignedIn ? money(state.summary.unassignedIn) : "" }),
        el("td", { class: "num", text: state.summary.unassignedOut ? money(state.summary.unassignedOut) : "" }),
        el("td", { class: "num", text: money(state.summary.unassignedIn - state.summary.unassignedOut) }),
        el("td", { class: "num", text: "" })
      ]));
    }
  }

  function categorySelect(selected, includeBlank) {
    var select = el("select", null, []);
    if (includeBlank) { select.appendChild(el("option", { value: "", text: "— no head —" })); }
    var kinds = {};
    (state.kinds || []).forEach(function (k) { kinds[k.code] = k.label; });
    var lastKind = null, holder = select;
    state.categories.forEach(function (category) {
      if (category.kind !== lastKind) {
        lastKind = category.kind;
        holder = el("optgroup", { label: kinds[category.kind] || category.kind }, []);
        select.appendChild(holder);
      }
      var option = el("option", { value: category.name, text: category.name });
      if (category.name === selected) { option.setAttribute("selected", "selected"); }
      holder.appendChild(option);
    });
    select.value = selected || "";
    return select;
  }

  function sourceChip(txn) {
    var label = { manual: "you set it", learned: "learned payee", rule: "rule", fuzzy: "similar name" }[txn.source] || "nothing matched";
    var tone = { manual: "blue", learned: "green", rule: "green", fuzzy: "amber" }[txn.source] || "red";
    var text = txn.source === "fuzzy" ? label + " " + txn.confidence + "%" : label;
    return el("span", { class: "chip " + tone, text: text });
  }

  function paintReview() {
    var list = $("review-list");
    clear(list);
    if (!state.review.length) {
      list.appendChild(el("li", { class: "none", text: state.summary.transactions
        ? "Nothing to review: every line in this period has a head."
        : "Nothing imported for this period yet." }));
      return;
    }
    state.review.forEach(function (txn) { list.appendChild(reviewCard(txn)); });
  }

  function reviewCard(txn) {
    var select = categorySelect(txn.category, true);
    var learn = el("input", { type: "checkbox", checked: "checked" });
    var save = el("button", { class: "btn primary", type: "button", text: "Save" });
    var acts = [select, el("label", { class: "inline" }, [learn, document.createTextNode("remember this payee")]), save];
    if (txn.source === "fuzzy") {
      var confirm = el("button", { class: "mini", type: "button", text: "Yes, " + txn.category + " is right" });
      confirm.addEventListener("click", function () {
        api("POST", "api/transaction/confirm", { id: txn.id })
          .then(function (out) { return after(out, txn); })
          .catch(function (err) { flash(err.message, "bad"); });
      });
      acts.push(confirm);
    }
    save.addEventListener("click", function () {
      api("PUT", "api/transaction", { id: txn.id, category: select.value, learn: learn.checked })
        .then(function (out) { return after(out, txn); })
        .catch(function (err) { flash(err.message, "bad"); });
    });

    return el("li", null, [
      el("div", { class: "head" }, [
        el("span", { class: "amt " + txn.direction, text: (txn.direction === "out" ? "−" : "+") + money(txn.amount) }),
        el("span", { class: "when", text: txn.date }),
        el("strong", { text: txn.payee || "(names nobody)" }),
        txn.vpa ? el("span", { class: "chip", text: txn.vpa }) : null,
        sourceChip(txn)
      ]),
      el("p", { class: "narr", text: txn.description }),
      el("p", { class: "why", text: txn.why }),
      el("div", { class: "acts" }, acts)
    ]);
  }

  function after(out, txn) {
    var who = txn.payee || "that line";
    flash(out.alsoSettled
      ? "Saved. " + out.alsoSettled + " other line(s) from " + who + " followed."
      : "Saved.", "ok");
    return load();
  }

  function paintTransactions() {
    var body = $("txns-table").tBodies[0];
    clear(body);
    var rows = state.transactions.filter(function (txn) { return inPeriod(txn.date); });
    rows.forEach(function (txn) {
      var select = categorySelect(txn.category, true);
      select.addEventListener("change", function () {
        api("PUT", "api/transaction", { id: txn.id, category: select.value, learn: $("learn-inline").checked })
          .then(function (out) { return after(out, txn); })
          .catch(function (err) { flash(err.message, "bad"); });
      });
      body.appendChild(el("tr", txn.category ? null : { class: "muted" }, [
        el("td", { class: "mono", text: txn.date }),
        el("td", { class: "num" + (txn.direction === "out" ? " neg" : ""),
          text: (txn.direction === "out" ? "−" : "+") + money(txn.amount) }),
        el("td", null, [
          el("strong", { text: txn.payee || "(names nobody)" }),
          el("span", { class: "sub2", text: txn.description })
        ]),
        el("td", null, [select]),
        el("td", null, [sourceChip(txn), el("span", { class: "sub2", text: txn.why })])
      ]));
    });
    if (!rows.length) {
      body.appendChild(el("tr", null, [el("td", { colspan: "5", class: "empty", text: "Nothing in this period." })]));
    }
  }

  function inPeriod(date) {
    var from = $("from").value, to = $("to").value;
    if (from && date < from) { return false; }
    if (to && date > to) { return false; }
    return true;
  }

  function paintRules() {
    var select = $("r-category");
    var chosen = select.value;
    clear(select);
    state.categories.forEach(function (category) {
      select.appendChild(el("option", { value: category.name, text: category.name }));
    });
    select.value = chosen && state.categories.some(function (c) { return c.name === chosen; }) ? chosen : select.options[0].value;

    var body = $("rules-table").tBodies[0];
    clear(body);
    var applies = { "": "in and out", "in": "money in", "out": "money out" };
    state.rules.slice().sort(function (a, b) {
      if (a.starter !== b.starter) { return a.starter ? 1 : -1; }
      return a.keyword.localeCompare(b.keyword);
    }).forEach(function (rule) {
      var edit = el("button", { class: "mini", type: "button", text: "Edit" });
      edit.addEventListener("click", function () {
        editingRule = rule.id;
        $("r-keyword").value = rule.keyword;
        $("r-direction").value = rule.direction || "";
        $("r-category").value = rule.category;
        $("r-save").textContent = "Save changes";
        $("r-cancel").hidden = false;
        $("r-keyword").focus();
      });
      var remove = el("button", { class: "mini danger", type: "button", text: "Delete" });
      remove.addEventListener("click", function () {
        api("DELETE", "api/rule?id=" + rule.id).then(function () {
          flash("Rule deleted.", "ok");
          return load();
        }).catch(function (err) { flash(err.message, "bad"); });
      });
      body.appendChild(el("tr", null, [
        el("td", { class: "mono", text: rule.keyword }),
        el("td", { text: applies[rule.direction || ""] }),
        el("td", { text: rule.category }),
        el("td", { text: rule.starter ? "shipped with the tool" : "yours" }),
        el("td", { class: "acts" }, [edit, remove])
      ]));
    });
  }

  function paintCategories() {
    var kindSelect = $("c-kind");
    if (!kindSelect.options.length) {
      state.kinds.forEach(function (kind) {
        kindSelect.appendChild(el("option", { value: kind.code, text: kind.label }));
      });
      kindSelect.addEventListener("change", paintKindHelp);
    }
    paintKindHelp();

    var used = {};
    state.transactions.forEach(function (txn) {
      if (txn.category && inPeriod(txn.date)) { used[txn.category] = (used[txn.category] || 0) + 1; }
    });
    var labels = {};
    state.kinds.forEach(function (kind) { labels[kind.code] = kind.label; });

    var body = $("cats-table").tBodies[0];
    clear(body);
    state.categories.forEach(function (category) {
      var edit = el("button", { class: "mini", type: "button", text: "Edit" });
      edit.addEventListener("click", function () {
        editingCategory = category.name;
        $("c-name").value = category.name;
        $("c-kind").value = category.kind;
        $("c-save").textContent = "Save changes";
        $("c-cancel").hidden = false;
        paintKindHelp();
        $("c-name").focus();
      });
      var remove = el("button", { class: "mini danger", type: "button", text: "Delete" });
      remove.addEventListener("click", function () {
        api("DELETE", "api/category?name=" + encodeURIComponent(category.name)).then(function (out) {
          flash("Deleted " + category.name + ": " + out.rules + " rule(s) and " + out.learned +
            " learned payee(s) went with it, and " + out.transactions + " line(s) went back through the rules.", "ok");
          return load();
        }).catch(function (err) { flash(err.message, "bad"); });
      });
      body.appendChild(el("tr", null, [
        el("td", { text: category.name }),
        el("td", { text: labels[category.kind] || category.kind }),
        el("td", { class: "num", text: String(used[category.name] || 0) }),
        el("td", { class: "acts" }, [edit, remove])
      ]));
    });
  }

  function paintKindHelp() {
    var chosen = $("c-kind").value;
    var match = (state.kinds || []).filter(function (kind) { return kind.code === chosen; })[0];
    $("kind-help").textContent = match ? match.label + ": " + match.help : "";
  }

  function paintLearned() {
    var body = $("learned-table").tBodies[0];
    clear(body);
    if (!state.learned.length) {
      body.appendChild(el("tr", null, [el("td", { colspan: "6", class: "empty",
        text: "Nothing learned yet. Put a line under a head with “remember this payee” ticked." })]));
      return;
    }
    state.learned.forEach(function (learned) {
      var forget = el("button", { class: "mini danger", type: "button", text: "Forget" });
      forget.addEventListener("click", function () {
        var query = "direction=" + encodeURIComponent(learned.direction) +
          "&vpa=" + encodeURIComponent(learned.vpa) + "&payee=" + encodeURIComponent(learned.payee);
        api("DELETE", "api/learned?" + query).then(function () {
          flash("Forgotten.", "ok");
          return load();
        }).catch(function (err) { flash(err.message, "bad"); });
      });
      body.appendChild(el("tr", null, [
        el("td", { text: learned.payee || "(names nobody)" }),
        el("td", { class: "mono", text: learned.vpa }),
        el("td", { text: learned.direction === "in" ? "money in" : "money out" }),
        el("td", { text: learned.category }),
        el("td", { class: "num", text: String(learned.count) }),
        el("td", { class: "acts" }, [forget])
      ]));
    });
  }

  function paintSettings() {
    $("set-bank").value = state.settings.bankLedger;
    $("set-company").value = state.settings.company || "";
    $("set-currency").value = state.settings.currency;
    $("set-fuzzy").value = state.settings.fuzzyPercent;
    $("set-fuzzy").setAttribute("min", state.defaults.fuzzyMin);
    $("set-fuzzy").setAttribute("max", state.defaults.fuzzyMax);
    $("set-dayfirst").value = state.settings.dayFirst ? "true" : "false";
    $("data-summary").textContent = state.transactions.length + " transaction(s), " +
      state.categories.length + " head(s), " + state.rules.length + " rule(s) and " +
      state.learned.length + " learned payee(s), all in " + state.dataFile;
  }

  // ---------- import ----------

  function showImport(report, failure) {
    var box = $("stmt-result");
    clear(box);
    if (failure) { box.appendChild(el("p", { class: "flash", "data-level": "bad", text: failure })); }
    if (!report) { return; }
    var list = el("dl", null, []);
    function pair(term, detail) {
      list.appendChild(el("dt", { text: term }));
      list.appendChild(el("dd", { text: detail }));
    }
    pair("read", report.read + " row(s) read, " + report.added + " added, " + report.skipped + " already in the book");
    var mapped = Object.keys(report.mapping || {}).map(function (role) { return role + " ← " + report.mapping[role]; });
    pair("columns", mapped.length ? mapped.join(" · ") : "none recognised");
    pair("dates", report.order === "clear"
      ? "unambiguous in this file"
      : "read as " + (report.dayFirst ? "day/month/year" : "month/day/year") +
        (report.order === "ambiguous" ? " (from your setting: this file does not say)" : " (the file settles it)"));
    box.appendChild(list);
    if (report.warnings && report.warnings.length) {
      box.appendChild(el("ul", null, report.warnings.map(function (warning) {
        return el("li", { text: warning });
      })));
    }
  }

  function importText(text, label) {
    return api("POST", "api/import", text, true).then(function (report) {
      showImport(report, null);
      flash(label + ": " + report.added + " line(s) added, " + report.skipped + " already there.", "ok");
      $("from").value = "";
      $("to").value = "";
      return load();
    }).catch(function (err) {
      showImport(err.payload && err.payload.report, err.message);
      flash(err.message, "bad");
    });
  }

  // ---------- wiring ----------

  function switchTab(name) {
    ["review", "books", "txns", "import", "rules", "settings"].forEach(function (tab) {
      $("panel-" + tab).hidden = tab !== name;
    });
    Array.prototype.forEach.call(document.querySelectorAll(".tabs button"), function (button) {
      button.setAttribute("aria-pressed", button.getAttribute("data-tab") === name ? "true" : "false");
    });
  }

  function start() {
    Array.prototype.forEach.call(document.querySelectorAll(".tabs button"), function (button) {
      button.addEventListener("click", function () { switchTab(button.getAttribute("data-tab")); });
    });

    $("apply-period").addEventListener("click", function () { load(); });
    $("whole-book").addEventListener("click", function () {
      $("from").value = "";
      $("to").value = "";
      load();
    });

    $("stmt-go").addEventListener("click", function () {
      var file = $("stmt-file").files[0];
      if (!file) { flash("Choose a statement file first.", "bad"); return; }
      file.text().then(function (text) { return importText(text, file.name); });
    });
    [["example-in", "statement-in.csv", "India example"], ["example-ph", "statement-ph.csv", "Philippines example"]]
      .forEach(function (bits) {
        $(bits[0]).addEventListener("click", function () {
          fetch("examples/" + bits[1]).then(function (response) { return response.text(); })
            .then(function (text) { return importText(text, bits[2]); })
            .catch(function (err) { flash(err.message, "bad"); });
        });
      });

    $("rule-form").addEventListener("submit", function (event) {
      event.preventDefault();
      api("PUT", "api/rule", {
        id: editingRule,
        keyword: $("r-keyword").value,
        direction: $("r-direction").value,
        category: $("r-category").value,
        starter: false
      }).then(function () {
        resetRuleForm();
        flash("Rule saved and everything re-categorised.", "ok");
        return load();
      }).catch(function (err) { flash(err.message, "bad"); });
    });
    $("r-cancel").addEventListener("click", resetRuleForm);

    $("cat-form").addEventListener("submit", function (event) {
      event.preventDefault();
      api("PUT", "api/category", {
        oldName: editingCategory,
        name: $("c-name").value,
        kind: $("c-kind").value
      }).then(function () {
        resetCategoryForm();
        flash("Head saved.", "ok");
        return load();
      }).catch(function (err) { flash(err.message, "bad"); });
    });
    $("c-cancel").addEventListener("click", resetCategoryForm);

    $("settings-form").addEventListener("submit", function (event) {
      event.preventDefault();
      api("PUT", "api/settings", {
        bankLedger: $("set-bank").value,
        company: $("set-company").value,
        currency: $("set-currency").value,
        fuzzyPercent: parseInt($("set-fuzzy").value, 10),
        dayFirst: $("set-dayfirst").value === "true"
      }).then(function () {
        flash("Settings saved.", "ok");
        return load();
      }).catch(function (err) { flash(err.message, "bad"); });
    });

    $("clear-txns").addEventListener("click", function () {
      if (!window.confirm("Remove every imported line? Your heads, rules and learned payees stay. This cannot be undone.")) { return; }
      api("DELETE", "api/transactions").then(function (out) {
        flash(out.removed + " line(s) removed.", "ok");
        $("from").value = "";
        $("to").value = "";
        return load();
      }).catch(function (err) { flash(err.message, "bad"); });
    });

    load();
  }

  function resetRuleForm() {
    editingRule = 0;
    $("r-keyword").value = "";
    $("r-direction").value = "";
    $("r-save").textContent = "Save rule";
    $("r-cancel").hidden = true;
  }

  function resetCategoryForm() {
    editingCategory = "";
    $("c-name").value = "";
    $("c-save").textContent = "Save head";
    $("c-cancel").hidden = true;
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", start);
  } else {
    start();
  }
})();
