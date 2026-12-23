"use strict";

const el = (id) => document.getElementById(id);
const statusNames = { OPEN: "Open", NEEDS_REVIEW: "Needs review", RESOLVED: "Resolved" };
const kindNames = {
  denial: "Denied claim", partial_payment: "Partial payment",
  unmatched_remittance: "Unmatched remittance", amount_mismatch: "Amount mismatch",
};
const reasons = {
  "DEMO-AUTH": "Authorization-related denial",
  "DEMO-DUP": "Possible duplicate claim",
  "DEMO-PARTIAL": "Partial payment",
};
const evidenceNames = {
  claim_line: "Submitted claim", remittance_line: "Payer remittance",
  authorization: "Authorization record", possible_duplicate: "Possible duplicate",
};
const findings = {
  authorization_found: "Matching authorization found",
  possible_duplicate: "Possible duplicate identified",
  insufficient_evidence: "Insufficient evidence",
};
const reviews = { AGREED: "Agreed with AI finding", CORRECTED: "Corrected AI finding" };
const fields = {
  claim_line_id: "Claim line", claim_id: "Claim", member_id: "Member",
  service_code: "Service", service_date: "Service date", submitted_cents: "Submitted amount",
  authorization_ref: "Submitted authorization reference", remittance_line_id: "Remittance line",
  outcome: "Payer outcome", paid_cents: "Paid amount", reason_code: "Reason code",
  authorization_id: "Authorization", valid_from: "Valid from", valid_to: "Valid through",
};
const money = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" });
const state = {
  cases: [], cursor: "", selected: "", detail: null, queueRequest: 0, detailRequest: 0,
  busyCase: "", savingCase: "", analyst: "", evidenceAnchors: new Map(),
};
const decisionForm = el("decision-form");
const importDialog = el("import-dialog");

function make(tag, text, className) {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  if (className) node.className = className;
  return node;
}

function notice(id, text, error = false) {
  const node = el(id);
  node.textContent = text;
  node.hidden = !text;
  node.dataset.error = String(error);
}

async function request(path, options) {
  const response = await fetch(path, options);
  const body = await response.json().catch(() => null);
  if (!response.ok || body === null) throw new Error(body?.error || `Request failed (HTTP ${response.status}).`);
  return body;
}

function casePath(id) {
  return `/api/v1/cases/${encodeURIComponent(id)}`;
}

function titleFor(item) {
  return (item.kind === "denial" && reasons[item.reason_code]) || kindNames[item.kind] || "Review case";
}

function asMoney(cents) {
  return typeof cents === "number" ? money.format(cents / 100) : "—";
}

function renderStatus(node, status) {
  node.textContent = statusNames[status] || status;
  node.dataset.status = status;
}

function updateSelection() {
  el("case-list").querySelectorAll("button").forEach((button) => {
    if (button.dataset.caseId === state.selected) button.setAttribute("aria-current", "true");
    else button.removeAttribute("aria-current");
  });
}

function renderQueue() {
  el("case-list").replaceChildren(...state.cases.map((item) => {
    const li = make("li");
    const button = make("button", undefined, "case-link");
    button.type = "button";
    button.dataset.caseId = item.id;
    const status = make("span", undefined, "status");
    renderStatus(status, item.status);
    button.append(make("span", item.id, "case-link-id"), make("span", titleFor(item), "case-link-title"), status);
    button.addEventListener("click", () => selectCase(item.id));
    li.append(button);
    return li;
  }));
  updateSelection();
  el("more-cases").hidden = !state.cursor;
}

async function loadQueue({ append = false, selectFirst = false } = {}) {
  const sequence = ++state.queueRequest;
  const params = new URLSearchParams({ limit: "25" });
  if (el("status-filter").value) params.set("status", el("status-filter").value);
  if (append && state.cursor) params.set("after", state.cursor);
  el("more-cases").disabled = true;
  notice("queue-message", "Loading cases…");
  try {
    const page = await request(`/api/v1/cases?${params}`);
    if (sequence !== state.queueRequest) return;
    state.cases = append ? state.cases.concat(page.cases) : page.cases;
    state.cursor = page.next_after || "";
    renderQueue();
    notice("queue-message", state.cases.length ? "" : "No cases in this view.");
    if (selectFirst) {
      const previous = state.cases.find((item) => item.id === state.selected);
      if (previous) return;
      if (state.cases.length) await selectCase(state.cases[0].id);
      else showEmpty("Import a batch or change the status filter.");
    }
  } catch (error) {
    if (sequence === state.queueRequest) notice("queue-message", error.message, true);
  } finally {
    if (sequence === state.queueRequest) el("more-cases").disabled = false;
  }
}

function showEmpty(text) {
  state.detailRequest++;
  state.selected = "";
  state.detail = null;
  updateSelection();
  el("case-detail").hidden = true;
  el("empty-case").hidden = false;
  el("empty-case").querySelector("p").textContent = text;
}

async function selectCase(id) {
  if (state.detail?.id === id) return;
  state.selected = id;
  state.detail = null;
  const sequence = ++state.detailRequest;
  updateSelection();
  el("case-detail").hidden = true;
  el("empty-case").hidden = false;
  el("empty-case").querySelector("p").textContent = "Loading case evidence…";
  notice("page-message", "");
  try {
    const item = await request(casePath(id));
    if (sequence !== state.detailRequest) return;
    renderDetail(item, true);
  } catch (error) {
    if (sequence !== state.detailRequest) return;
    showEmpty("Choose a case from the review queue to try again.");
    notice("page-message", error.message, true);
  }
}

function fact(label, value) {
  const row = make("div");
  row.append(make("dt", label), make("dd", value));
  return row;
}

function prettyField(key, value) {
  if (key.endsWith("_cents")) return asMoney(value);
  if (!value) return "Not provided";
  if (key === "service_date" || key === "valid_from" || key === "valid_to") return String(value).slice(0, 10);
  return String(value);
}

function renderEvidence(records) {
  state.evidenceAnchors = new Map();
  const cards = records.map((entry, index) => {
    const card = make("article", undefined, "evidence-card");
    card.id = `evidence-${index}`;
    state.evidenceAnchors.set(`${entry.type}:${entry.id}`, card.id);
    const facts = make("dl");
    for (const [key, label] of Object.entries(fields)) {
      if (Object.hasOwn(entry.record, key) && entry.record[key] !== entry.id) {
        facts.append(fact(label, prettyField(key, entry.record[key])));
      }
    }
    card.append(make("h4", evidenceNames[entry.type] || "Source record"), make("p", entry.id, "muted"), facts);
    return card;
  });
  el("evidence").replaceChildren(...cards);
}

function renderFinding(record) {
  const result = record?.result;
  el("finding").hidden = !result;
  el("finding-review-field").hidden = !result;
  if (!result) {
    notice("investigation-message", "No investigation recorded. You can investigate or review the evidence manually.");
    return;
  }
  notice("investigation-message", `Saved investigation #${record.investigation_id}`);
  el("finding-title").textContent = findings[result.finding] || "Investigation finding";
  el("finding-explanation").textContent = result.explanation;
  el("finding-action").textContent = result.proposed_action;
  el("finding-citations").replaceChildren(...result.evidence.map((citation) => {
    const li = make("li");
    const anchor = state.evidenceAnchors.get(`${citation.type}:${citation.id}`);
    const label = `${evidenceNames[citation.type] || "Source"} ${citation.id}`;
    if (anchor) {
      const link = make("a", label);
      link.href = `#${anchor}`;
      li.append(link);
    } else li.textContent = label;
    return li;
  }));
}

function renderHistory(decisions) {
  el("empty-history").hidden = decisions.length !== 0;
  el("decision-history").replaceChildren(...[...decisions].reverse().map((decision) => {
    const li = make("li");
    const historyTitle = `${decision.analyst} · ${statusNames[decision.to_status] || decision.to_status}`;
    li.append(make("strong", historyTitle), make("p", decision.note));
    if (decision.investigation_id) {
      li.append(make("small", `${reviews[decision.finding_review]} · Investigation #${decision.investigation_id}`));
    }
    li.append(make("small", new Date(decision.decided_at).toLocaleString()));
    return li;
  }));
}

function updateButtons() {
  const currentCase = state.detail?.id;
  el("investigate").disabled = Boolean(state.busyCase) || !currentCase;
  el("investigate").textContent = state.busyCase === currentCase ? "Investigating…" : "Investigate case";
  el("save-decision").disabled = Boolean(state.savingCase);
}

function renderDetail(item, resetForm) {
  state.detail = item;
  el("empty-case").hidden = true;
  el("case-detail").hidden = false;
  el("case-id").textContent = item.id;
  el("case-title").textContent = titleFor(item);
  renderStatus(el("case-status"), item.status);
  el("case-reason").textContent = item.reason_code ? `Payer reason code ${item.reason_code}` : kindNames[item.kind] || "";
  el("case-facts").replaceChildren(fact("Submitted", asMoney(item.submitted_cents)), fact("Paid", asMoney(item.paid_cents)), fact("Claim line", item.claim_line_id));
  renderEvidence(item.evidence_records);
  renderFinding(item.latest_investigation);
  renderHistory(item.decisions);
  if (resetForm) {
    decisionForm.reset();
    decisionForm.elements.namedItem("analyst").value = state.analyst;
  }
  const options = [new Option("Select a status", "")];
  if (item.status === "OPEN") options.push(new Option("Needs review", "NEEDS_REVIEW"));
  options.push(new Option("Resolved", "RESOLVED"));
  el("decision-status").replaceChildren(...options);
  decisionForm.hidden = item.status === "RESOLVED";
  notice("decision-message", item.status === "RESOLVED" ? "This case is resolved. Its review history is below." : "");
  if (state.busyCase === item.id) notice("investigation-message", "The local model is reading case evidence…");
  updateButtons();
}

async function investigate() {
  const current = state.detail;
  if (!current || state.busyCase) return;
  const id = current.id;
  state.busyCase = id;
  updateButtons();
  notice("investigation-message", "The local model is reading case evidence…");
  try {
    const result = await request(`${casePath(id)}/investigations`, { method: "POST" });
    if (state.detail?.id !== id) return;
    state.detail.latest_investigation = {
      investigation_id: result.investigation_id,
      investigated_at: result.investigated_at,
      result,
    };
    decisionForm.elements.namedItem("finding_review").value = "";
    renderFinding(state.detail.latest_investigation);
  } catch (error) {
    if (state.detail?.id === id) notice("investigation-message", error.message, true);
  } finally {
    state.busyCase = "";
    updateButtons();
  }
}

async function saveDecision(event) {
  event.preventDefault();
  const item = state.detail;
  if (!item || state.savingCase) return;
  const data = new FormData(decisionForm);
  state.analyst = data.get("analyst");
  const body = { analyst: state.analyst, note: data.get("note"), to_status: data.get("to_status") };
  if (data.get("finding_review") && item.latest_investigation) {
    body.finding_review = data.get("finding_review");
    body.investigation_id = item.latest_investigation.investigation_id;
  }
  state.savingCase = item.id;
  updateButtons();
  notice("decision-message", "Saving…");
  try {
    const decision = await request(`${casePath(item.id)}/decisions`, {
      method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
    });
    if (state.detail?.id === item.id) {
      state.detail.status = decision.to_status;
      state.detail.decisions.push(decision);
      renderDetail(state.detail, true);
      notice("decision-message", "Decision saved in the case history.");
    }
    await loadQueue();
  } catch (error) {
    if (state.detail?.id === item.id) notice("decision-message", error.message, true);
  } finally {
    state.savingCase = "";
    updateButtons();
  }
}

async function importRecords(path, body) {
  const buttons = [el("import-sample"), el("import-files")];
  buttons.forEach((button) => { button.disabled = true; });
  notice("import-message", "Importing records…");
  try {
    const imported = await request(path, { method: "POST", body });
    importDialog.close();
    el("import-form").reset();
    el("status-filter").value = "";
    await loadQueue({ selectFirst: true });
    const count = imported.report.cases.length;
    notice("page-message", imported.replayed
      ? "This batch was already imported. Existing cases and decisions were kept."
      : `Import complete. ${count} cases added to the review queue.`);
  } catch (error) {
    notice("import-message", error.message, true);
  } finally {
    buttons.forEach((button) => { button.disabled = false; });
  }
}

el("open-import").addEventListener("click", () => {
  notice("import-message", "");
  importDialog.showModal();
});
el("close-import").addEventListener("click", () => importDialog.close());
el("import-sample").addEventListener("click", () => importRecords("/api/v1/imports/sample"));
el("import-form").addEventListener("submit", (event) => {
  event.preventDefault();
  importRecords("/api/v1/imports", new FormData(event.currentTarget));
});
el("investigate").addEventListener("click", investigate);
decisionForm.addEventListener("submit", saveDecision);
el("status-filter").addEventListener("change", () => loadQueue({ selectFirst: true }));
el("more-cases").addEventListener("click", () => loadQueue({ append: true }));
loadQueue({ selectFirst: true });
