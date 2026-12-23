const app = document.querySelector("#app"),
  modal = document.querySelector("#modal"),
  toast = document.querySelector("#toast");
const premium = "Premium",
  normal = "Normal",
  kinds = [premium, normal];
const esc = (s) =>
  String(s).replace(
    /[&<>"']/g,
    (c) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        c
      ],
  );
const stamp = new Intl.DateTimeFormat("pt-BR", {
  timeZone: "America/Sao_Paulo",
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  fractionalSecondDigits: 3,
});
const time = (v) => stamp.format(new Date(v));
const num = (n) => String(n).padStart(2, "0");
const step = (k) => (k === premium ? 10 : 5);
const total = (rows) => rows.reduce((sum, z) => sum + z.Price, 0);
const gift = (k) =>
  `<svg class="gift" viewBox="0 0 60 60" aria-hidden="true"><g fill="${k === normal ? "#27785c" : "#deb25e"}"><rect x="8" y="24" width="44" height="32" rx="4"/><rect x="8" y="25" width="44" height="8" fill="#0002"/><rect x="5" y="17" width="50" height="12" rx="3"/></g><g stroke="${k === normal ? "#f0c270" : "#ac2936"}" fill="none" stroke-width="4"><path d="M30 18C30 -4 0 4 17 15L30 19C34 -6 58 5 44 14L30 19"/><path d="M30 17V56" stroke-width="9"/></g></svg>`;
const seal = '<img class="seal" alt="" src="/icon.svg">';
const button = (id, text, cls = "", off = false) =>
  `<button type="button" data-act="${id}" class="${cls}" ${off ? "disabled" : ""}>${text}</button>`;
const chip = (text, off = false) =>
  `<span class="chip ${off ? "off" : ""}">${text}</span>`;
const heading = (label, title, sub = "") =>
  `<div><div class="kicker">${label}</div><h1>${title}</h1>${sub ? "<p>" + sub + "</p>" : ""}</div>`;
const note = (label, value) =>
  `<div><small>${label}</small><span class="amount">${value}</span></div>`;
const account = (value = "") =>
  `<label for="login">Acesso</label><input id="login" name="Login" maxlength="32" autocapitalize="none" autocorrect="off" autocomplete="username" value="${esc(value)}" required>`;
const password = (newPass = false) =>
  `<label for="pass">${newPass ? "Nova senha · mínimo de 6 caracteres" : "Senha"}</label><div class="password"><input name="Password" id="pass" type="password" autocomplete="${newPass ? "new" : "current"}-password" minlength="6" required>${button("show", "Mostrar", "plain")}</div>`;
const won = (id, k) => S.Sales.find((z) => z.Winner === id && z.Kind === k);
const remaining = (k) =>
  S.Capacity - S.Sales.filter((z) => z.Kind === k).length;
const done = () => S.Sales.length === S.Capacity * 2;
const last = () => S.Sales.at(-1);
const title = (z) => z.Kind + " " + num(z.Number) + " / " + S.Capacity;
const mine = () => S.Sales.filter((z) => z.Winner === S.Me.ID);
const next = () => step(S.Active.Kind) + (S.Active.Bids[0]?.Amount || 0);
let S = null,
  stream,
  online = false,
  heartbeat = 0,
  busy = false,
  tab = "round",
  kind = premium,
  seen = 0,
  confirmAction,
  noticeTimer,
  lastBid = 0;
function notice(msg) {
  clearTimeout(noticeTimer);
  toast.textContent = msg;
  toast.hidden = false;
  noticeTimer = setTimeout(() => (toast.hidden = true), 2200);
}
function login() {
  stream?.close();
  stream = null;
  S = null;
  online = false;
  modal.close();
  modal.replaceChildren();
  tab = "round";
  seen = 0;
  kind = premium;
  app.innerHTML = `<section class="login"><div class="gate"><div class="note">${seal}<h1>Banco Lima’s</h1><p>Leilão de Natal dos Limas</p><div class="flourish">✦</div></div><form id="access"><h2>Boas-vindas!</h2><p>Entre com o seu acesso e sua senha.</p>${account()}${password()}<p id="error" role="alert"></p><button class="full">Entrar</button><small>Esqueceu a senha? Fale com o leiloeiro.</small></form></div></section>`;
}
function render() {
  if (!S) return;
  const tabs = S.Admin
    ? [
        ["round", "Rodada"],
        ["people", "Participantes"],
        ["history", "Histórico"],
      ]
    : [];
  const nav = tabs
    .map(
      ([id, name]) =>
        `<button data-act="${id}" aria-current="${tab === id}">${name}</button>`,
    )
    .join("");
  const header = `<header><div class="brand">${seal}Banco Lima’s</div>${nav ? "<nav>" + nav + "</nav>" : ""}<div class="headright">${online ? chip("Ao vivo") : chip("Reconectando", true)}${button("exit", "Sair", "plain")}</div></header>`;
  const body = S.Admin
    ? tab === "people"
      ? people()
      : tab === "history"
        ? historyPage()
        : auction()
    : participant();
  app.innerHTML = `<div class="sheet">${header}${body}</div>`;
  if (!online || busy)
    for (const b of app.querySelectorAll(".write")) b.disabled = true;
}
function connect() {
  stream?.close();
  const current = (stream = new EventSource("/api/events"));
  current.addEventListener("expired", () => {
    if (current === stream) login();
  });
  current.onerror = () => {
    if (current === stream) {
      if (current.readyState === EventSource.CLOSED) {
        current.close();
        setTimeout(() => { if (current === stream) boot(); }, 1200);
      }
      online = false;
      render();
    }
  };
  current.onmessage = (e) => {
    if (current !== stream) return;
    const data = JSON.parse(e.data);
    heartbeat = Date.now();
    if (online && JSON.stringify(S) === JSON.stringify(data)) return;
    if (S?.Active?.ID !== data.Active?.ID) toast.hidden = true;
    const was = S;
    online = true;
    S = data;
    if (!was && S.Admin && S.Players.length < S.Capacity) tab = "people";
    if (
      was?.Active?.Bids[0]?.ID === S.Me?.ID &&
      S.Me &&
      S.Active?.ID === was?.Active?.ID &&
      S.Active?.Bids[0]?.ID !== S.Me.ID
    )
      notice("Seu lance foi superado.");
    if (remaining(kind) === 0) kind = remaining(normal) ? normal : premium;
    if (
      modal.open &&
      confirmAction?.Version != null &&
      confirmAction.Version !== S.Version
    ) {
      modal.close();
      notice("A rodada mudou. Confira a nova oferta.");
    }
    render();
  };
}
function resync() {
  if (!S) return;
  online = false;
  render();
  connect();
}
document.addEventListener("visibilitychange", () => {
  if (!document.hidden) resync();
});
window.addEventListener("online", resync);
window.addEventListener("offline", () => {
  online = false;
  stream?.close();
  render();
});
window.addEventListener("pageshow", (e) => {
  if (e.persisted) resync();
});
setInterval(() => {
  if (S && !document.hidden && Date.now() - heartbeat > 16000) {
    heartbeat = Date.now();
    resync();
  }
}, 3000);
async function boot() {
  try {
    const response = await fetch("/api/state", { cache: "no-store" });
    if (response.status === 401) return login();
    if (!response.ok) throw Error();
    S = await response.json();
    if (S.Admin && S.Players.length < S.Capacity) tab = "people";
    if (!remaining(premium)) kind = normal;
    heartbeat = Date.now();
    render();
    connect();
  } catch {
    app.innerHTML =
      '<div class="login"><p>Sem conexão. Tentando novamente…</p></div>';
    setTimeout(boot, 3000);
  }
}
async function send(data) {
  if (busy) return;
  if (!online && data.Action !== "login") return notice("Aguarde a reconexão.");
  busy = true;
  const form = document.querySelector("dialog[open] form, #access");
  if (form) form.querySelector(".full").disabled = true;
  if (S) render();
  const ctl = new AbortController(),
    timer = setTimeout(() => ctl.abort(), 10000);
  try {
    const RequestID = Array.from(
      crypto.getRandomValues(new Uint32Array(4)),
    ).join("-");
    const r = await fetch("/api/command", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Limas": "1" },
      body: JSON.stringify({ ...data, RequestID }),
      signal: ctl.signal,
    });
    if (!r.ok) {
      const msg = (await r.text()).trim();
      if (r.status === 401 && S) login();
      if (r.status === 409) {
        modal.close();
        resync();
      }
      const field = document.querySelector("dialog[open] #error, #access #error");
      if (field) field.textContent = msg;
      else notice(msg);
      return;
    }
    modal.close();
    if (data.Action === "login") await boot();
    if (data.Action === "logout") login();
    if (data.Action === "register" || data.Action === "reset") {
      modal.replaceChildren();
      notice("Cadastro salvo.");
    }
  } catch {
    modal.close();
    notice(
      "Conexão interrompida. Confira o resultado antes de tentar de novo.",
    );
    if (S) resync();
    else boot();
  } finally {
    clearTimeout(timer);
    busy = false;
    if (form) form.querySelector(".full").disabled = false;
    if (S) render();
  }
}

function people() {
  return `<div class="stack"><div class="between wrap">${heading("Leiloeiro", "Participantes", S.Players.length + " de " + S.Capacity + " cadastrados · " + S.Present + " no salão")}${!S.Started && S.Players.length < S.Capacity ? button("new", "Cadastrar participante", "write") : button("round", "Ir para a rodada")}</div>
 <div class="panel"><small>Endereço do salão · use a mesma rede Wi-Fi</small><strong>${esc(location.origin)}</strong></div>
 <div>${S.Players.map((p) => `<div class="person between"><div><strong>${esc(p.Name)} · ${p.Balance} Limas</strong><small>@${esc(p.Login)} · ${p.Online ? (p.Joined ? "No salão" : "Na conta") : "Offline"}</small><small>${kinds.filter((k) => won(p.ID, k)).join(" + ")}</small></div>${button("edit-" + p.ID, S.Started ? "Nova senha" : "Editar", "soft write")}</div>`).join("") || "<p>Cadastre os jogadores e entregue o acesso e a senha de cada um em particular.</p>"}</div></div>`;
}
function edit(id) {
  const u = S.Players.find((p) => p.ID === id);
  confirmAction = null;
  modal.innerHTML = `<form id="profile" data-id="${id}"><h2>${S.Started ? "Nova senha de " + esc(u.Name) : id ? "Editar participante" : "Novo participante"}</h2>
 ${S.Started ? "" : '<label for="name">Nome</label><input id="name" name="Name" required maxlength="32" value="' + esc(u?.Name || "") + '">' + account(u?.Login)}
 ${password(true)}${id ? '<small class="info">Ao salvar, a pessoa precisará entrar novamente.</small>' : ""}
 <p id="error" role="alert"></p><button class="full">Salvar</button>${button("back", "Cancelar", "plain full")}</form>`;
  modal.showModal();
}
function logs(personal) {
  const list = personal ? mine() : S.Sales;
  return `<div>${personal ? '<div class="between record"><b>Saldo inicial</b><strong>+100 Limas</strong></div>' : ""}${
    list
      .slice()
      .reverse()
      .map(
        (z) =>
          `<div class="record between"><div><b>${z.Kind} ${num(z.Number)}${personal ? "" : " · " + esc(z.Name)}</b><small>${z.Direct ? "Entrega sem lance" : "Lance vencedor"} · ${time(z.At)}</small></div><strong>${personal ? "−" : ""}${z.Price} Limas</strong></div>`,
      )
      .join("") || "<p>Nenhuma venda ainda.</p>"
  }</div>`;
}
function historyPage() {
  const paid = total(S.Sales);
  return `<div class="stack">${heading("Leiloeiro", done() ? "Leilão encerrado" : "Histórico", S.Sales.length + " de " + 2 * S.Capacity + " presentes vendidos")}
 <div class="note between">${note("Total debitado", paid + " Limas")}<div class="right">${note("Saldo total", S.Players.length * 100 - paid + " Limas")}</div></div>
 <div class="between wrap">${kinds.map((k) => "<b>" + k + " · " + total(S.Sales.filter((z) => z.Kind === k)) + " Limas</b>").join("")}</div>${logs(false)}</div>`;
}
function setup() {
  const ready = S.Players.length === S.Capacity;
  const left = remaining(kind);
  const direct = kind === premium && left === 1 && ready;
  const p = direct && S.Players.find((p) => !won(p.ID, premium));
  const warn = kind === normal && remaining(premium);
  return `<div class="stack"><div class="between wrap">${heading("Leiloeiro", "Iniciar uma rodada", S.Players.length + " de " + S.Capacity + " cadastrados · 100 Limas por pessoa")}${chip(S.Present + " no salão", S.Present !== S.Capacity)}</div>
 <h2>Qual presente vai a leilão?</h2>
 <div class="two">${kinds.map((k) => `<button class="choice" data-act="${k}" aria-pressed="${k === kind}" ${remaining(k) ? "" : "disabled"}><span class="row">${gift(k)}<b>${k}</b></span><span class="info">${remaining(k)} de ${S.Capacity} disponíveis</span><hr><strong>Abertura de ${step(k)} Limas</strong><small>Aumento de ${step(k)} em ${step(k)}</small></button>`).join("")}</div>
 <div class="tip"><div>${direct ? "<strong>Último premium para " + esc(p.Name) + "</strong><p>Entrega sem lance por 90 Limas. " + (p.Balance >= 90 ? "Restarão " + (p.Balance - 90) + " Limas." : "Saldo insuficiente. A entrega está bloqueada.") + "</p>" : remaining(premium) ? "<strong>Comece pelos premium</strong><p>Assim, a última pessoa terá saldo para o débito de 90 Limas.</p>" : "<strong>Agora é a vez dos normais!</strong><p>Até o último presente precisa de um lance.</p>"}</div></div>
 ${S.Present < S.Capacity ? "<small>Há pessoas fora do salão. Confira a lista antes de começar.</small>" : ""}
 <div class="between sticky"><strong>${kind} ${num(S.Capacity - left + 1)} / ${S.Capacity}</strong>${!ready ? button("people", "Completar cadastros") : button("start", direct ? "Conferir entrega" : "Iniciar rodada", "write", direct && p.Balance < 90)}</div></div>`;
}
function auction() {
  const r = S.Active;
  if (!r) {
    const z = last();
    if (z && z.ID > seen)
      return `<div class="stack">${heading(title(z), z.Direct ? "Entrega confirmada" : "Vendido!", "Venda registrada no histórico.")}<div class="note between">${note("Vencedor", esc(z.Name))}<div class="right">${note("Valor", z.Price + " Limas")}</div></div>
 <h2>Saldo restante de ${esc(z.Name)} · ${S.Players.find((p) => p.ID === z.Winner).Balance} Limas</h2><p>${remaining(premium)} premium e ${remaining(normal)} normais restantes.</p>${button(done() ? "history" : "next", done() ? "Resultado final" : "Próximo presente")}</div>`;
    return done() ? historyPage() : setup();
  }
  const b = r.Bids[0];
  return `<div class="stack"><div class="between wrap">${heading("Em disputa", title(r), S.Present + " no salão · De " + step(r.Kind) + " em " + step(r.Kind) + " Limas")}${chip(remaining(r.Kind) + " sem vitória")}</div>
 <div class="note between">${note(b ? "Na liderança" : "Lance inicial", b ? esc(b.Name) : step(r.Kind) + " Limas")}<div class="right">${note(b ? "Maior lance" : "Ofertas", b ? b.Amount + " Limas" : "Nenhuma")}</div></div>
 <h2>${b ? "Melhores ofertas" : "Quem dá o primeiro lance?"}</h2><div>${r.Bids.map((v, i) => `<div class="rank record lead"><b>${i + 1}º</b><span>${esc(v.Name)}</span><small>${time(v.At)}</small><strong>${v.Amount} Limas</strong></div>`).join("") || "<p>As ofertas aparecerão aqui em tempo real.</p>"}</div></div>
 <div class="between sticky">${b ? "<div><strong>Ao encerrar, só o vencedor paga.</strong><small>Saldo após a venda · " + (S.Players.find((p) => p.ID === b.ID).Balance - b.Amount) + " Limas</small></div>" : button("cancel", "Cancelar sem lances", "plain write")}${button("close", "Encerrar rodada", "danger write", !b)}</div>`;
}
function participant() {
  const p = S.Me,
    r = S.Active,
    z = last();
  let body = "";
  const row = (k) =>
    `<div class="between panel"><div class="row">${gift(k)}<b>${k}</b></div><strong>${won(p.ID, k) ? "Já ganhou" : p.Joined ? "Disponível" : step(k) + " em " + step(k)}</strong></div>`;
  if (!p.Joined)
    body = `<div class="stack"><div><h2>Leilão de Natal</h2><p>${S.Capacity} participantes · ${2 * S.Capacity} presentes</p></div>${kinds.map(row).join("")}<p>Você pode ganhar um presente de cada categoria.</p>${button("join", r ? "Entrar na rodada" : "Entrar no salão", "full write")}</div>`;
  else if (done())
    body = `<h2>Feliz Natal, ${esc(p.Name)}!</h2><p>Leilão encerrado · Seu extrato</p>${logs(true)}`;
  else if (!r)
    body = `<div class="stack">${z ? `<div>${gift(z.Kind)}<h2>${p.ID === z.Winner ? "O presente é seu!" : esc(z.Name) + " levou o presente!"}</h2><p>${title(z)} · ${z.Price} Limas${z.Direct ? " · Sem lance" : ""}</p></div>` : "<div><h2>Você está no salão</h2><p>Aguarde o sinal do leiloeiro.</p></div>"}${kinds.map(row).join("")}<small>${S.Present} de ${S.Capacity} no salão</small>${button("wait", "Aguardando o leiloeiro", "full", true)}</div>`;
  else {
    const b = r.Bids[0],
      amount = next(),
      own = b?.ID === p.ID,
      locked = won(p.ID, r.Kind);
    const reason = locked
      ? "Você já ganhou um " + r.Kind.toLowerCase() + "."
      : own
        ? "Você está liderando"
        : amount > p.Balance
          ? "Saldo insuficiente"
          : "";
    const atRisk =
      !own &&
      !reason &&
      p.Balance - amount < step(kinds.find((k) => k !== r.Kind)) &&
      mine().length === 0;
    body = `${gift(r.Kind)}<h2>${title(r)}</h2><p>Lances de ${step(r.Kind)} em ${step(r.Kind)} Limas</p><hr>
 <strong class="accent" aria-live="polite">${!b ? "Sem lances" : own ? "Você está na frente" : esc(b.Name) + " está na frente"}</strong><div class="amount">${b?.Amount || amount} Limas</div>
 <div class="sticky"><p>${!online ? "Reconectando…" : locked ? "Acompanhe a rodada." : atRisk ? "O saldo não cobrirá o outro presente." : reason && !own ? "Acompanhe a rodada." : "Se vencer, sobram " + (p.Balance - (own ? b.Amount : amount)) + " Limas."}</p>
 ${button("bid", reason || "Dar lance de " + amount + " Limas", "full write", !!reason)}</div>`;
  }
  return `<section class="game"><div class="between"><h1>Olá, ${esc(p.Name)}!</h1>${!done() ? button("statement", "Extrato", "plain") : ""}</div><div class="note info">${note("Seu saldo", p.Balance + " Limas")}</div>${body}</section>`;
}
function dialog(title, body, action, label = "Confirmar") {
  confirmAction = action;
  modal.innerHTML = `<h2>${title}</h2>${body}<div class="row">${button("back", action ? "Voltar" : "Fechar", "soft")}${action ? button("confirm", label, "danger") : ""}</div>`;
  modal.showModal();
}
function start() {
  const n = remaining(kind);
  const cmd = {
    Action: "start",
    Kind: kind,
    Number: S.Capacity - n + 1,
    Version: S.Version,
  };
  if (kind === premium && n === 1) {
    const p = S.Players.find((p) => !won(p.ID, premium));
    return dialog(
      "Último premium",
      `<p>${esc(p.Name)} recebe o presente sem lance. Debitar 90 Limas e deixar ${p.Balance - 90} Limas de saldo?</p>`,
      { ...cmd, Action: "deliver", ID: p.ID },
      "Confirmar entrega",
    );
  }
  if (S.Present < S.Capacity || (kind === normal && remaining(premium))) {
    return dialog(
      "Abrir " + kind + "?",
      `<p>${S.Present} de ${S.Capacity} pessoas no salão.</p>${kind === normal && remaining(premium) ? "<p>Começar pelos normais pode impedir o débito de 90 no último premium.</p>" : ""}`,
      cmd,
      "Iniciar rodada",
    );
  }
  send(cmd);
}
document.addEventListener("submit", (e) => {
  e.preventDefault();
  const f = e.target;
  send({
    Action: f.id === "access" ? "login" : S.Started ? "reset" : "register",
    ID: Number(f.dataset.id || 0),
    ...Object.fromEntries(new FormData(f)),
  });
});
document.addEventListener("click", (e) => {
  const b = e.target.closest("button[data-act]");
  if (!b || b.disabled) return;
  const a = b.dataset.act;
  if (a === "show") {
    const p = document.querySelector("#pass");
    p.type = p.type === "password" ? "text" : "password";
    b.textContent = p.type === "password" ? "Mostrar" : "Ocultar";
    return;
  }
  if (a === "back") return modal.close();
  if (!S || busy) return;
  if (a === "confirm") {
    modal.close();
    return send(confirmAction);
  }
  if (a === "exit")
    return dialog(
      "Sair da conta?",
      "<p>Seu saldo e suas compras ficam salvos.</p>",
      { Action: "logout" },
      "Sair",
    );
  if (["round", "people", "history"].includes(a)) tab = a;
  if (kinds.includes(a)) kind = a;
  if (a === "next") seen = last().ID;
  if (a === "new" || a.startsWith("edit-"))
    return edit(Number(a.split("-")[1] || 0));
  if (a === "statement") return dialog("Meu extrato", logs(true));
  if (a === "join") return send({ Action: "join" });
  if (a === "start") return start();
  const cmd = { Action: a, Version: S.Version, Round: S.Active?.ID };
  if (a === "bid") {
    if (Date.now() - lastBid < 550) return;
    lastBid = Date.now();
    cmd.Amount = next();
    if (
      mine().length === 0 &&
      S.Me.Balance - cmd.Amount < step(kinds.find((k) => k !== S.Active.Kind))
    )
      return dialog(
        "Usar o saldo?",
        `<p>Se ganhar por ${cmd.Amount} Limas, você não terá saldo para o outro presente.</p>`,
        cmd,
        "Dar lance",
      );
    return send(cmd);
  }
  if (a === "cancel")
    return dialog(
      "Cancelar a rodada?",
      "<p>O presente ficará disponível para uma nova rodada.</p>",
      cmd,
      "Cancelar rodada",
    );
  if (a === "close") {
    const leader = S.Active.Bids[0];
    return dialog(
      "Encerrar a rodada?",
      `<p>${title(S.Active)}</p><div class="panel info"><h3>${esc(leader.Name)} · ${leader.Amount} Limas</h3><p>Saldo após a venda · ${S.Players.find((p) => p.ID === leader.ID).Balance - leader.Amount} Limas</p></div><p>A venda será definitiva.</p>`,
      cmd,
      "Confirmar venda",
    );
  }
  render();
});
boot();
