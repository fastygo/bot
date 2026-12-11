const logEl = document.getElementById("log");
const whoEl = document.getElementById("who");
let token = sessionStorage.getItem("bot_token") || "";
let es;

function line(cls, html) {
  const d = document.createElement("div");
  d.className = "msg " + cls;
  d.innerHTML = html;
  logEl.appendChild(d);
  logEl.scrollTop = logEl.scrollHeight;
}

function renderMarkup(msg) {
  const rows = (((msg.reply_markup || {}).inline_keyboard) || []);
  if (!rows.length) return "";
  const wrap = document.createElement("div");
  wrap.className = "btns";
  for (const row of rows) {
    for (const b of row) {
      const btn = document.createElement("button");
      btn.textContent = b.text;
      btn.onclick = () => callback(msg.message_id, b.callback_data);
      wrap.appendChild(btn);
    }
  }
  return wrap.outerHTML;
}

function showMessage(msg, cls) {
  const name = (msg.from && msg.from.first_name) || (cls === "me" ? "me" : "bot");
  const text = msg.text || msg.caption || JSON.stringify(msg);
  line(cls, `<strong>${name}:</strong> ${escapeHtml(text)}${renderMarkup(msg)}`);
}

function escapeHtml(s) {
  return String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
}

async function join() {
  const first_name = document.getElementById("name").value || "User";
  const res = await fetch("/chat/session", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ first_name }),
  });
  const body = await res.json();
  if (!body.ok) { line("sys", "join failed"); return; }
  token = body.token;
  sessionStorage.setItem("bot_token", token);
  whoEl.textContent = "Signed in as " + first_name + " (chat_id " + body.chat.id + ")";
  connect();
}

function authHeaders() {
  return { Authorization: "Bearer " + token, "Content-Type": "application/json" };
}

async function send() {
  const input = document.getElementById("text");
  const text = input.value.trim();
  if (!text || !token) return;
  const res = await fetch("/chat/messages", {
    method: "POST",
    headers: authHeaders(),
    body: JSON.stringify({ text }),
  });
  const body = await res.json();
  if (body.ok && body.result) showMessage(body.result, "me");
  input.value = "";
}

async function callback(message_id, data) {
  if (!data) return;
  await fetch("/chat/callback", {
    method: "POST",
    headers: authHeaders(),
    body: JSON.stringify({ message_id, data }),
  });
}

function connect() {
  if (!token) return;
  if (es) es.close();
  es = new EventSource("/chat/stream", { withCredentials: true });
  // EventSource cannot set Authorization; also send cookie from /session.
  // Fallback: poll via fetch stream if EventSource has no bearer.
  es.close();
  streamFetch();
}

async function streamFetch() {
  const res = await fetch("/chat/stream", { headers: { Authorization: "Bearer " + token } });
  if (!res.ok) {
    line("sys", "stream unauthorized — join first");
    return;
  }
  const reader = res.body.getReader();
  const dec = new TextDecoder();
  let buf = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buf += dec.decode(value, { stream: true });
    let idx;
    while ((idx = buf.indexOf("\n\n")) >= 0) {
      const chunk = buf.slice(0, idx);
      buf = buf.slice(idx + 2);
      let event = "message";
      let data = "";
      for (const line of chunk.split("\n")) {
        if (line.startsWith("event:")) event = line.slice(6).trim();
        if (line.startsWith("data:")) data += line.slice(5).trim();
      }
      if (!data) continue;
      try {
        const payload = JSON.parse(data);
        if (event === "message" || event === "edited_message") showMessage(payload, "bot");
        else line("sys", event + " " + data);
      } catch {
        line("sys", data);
      }
    }
  }
}

document.getElementById("join").onclick = join;
document.getElementById("send").onclick = send;
document.getElementById("text").addEventListener("keydown", (e) => {
  if (e.key === "Enter") send();
});
if (token) {
  whoEl.textContent = "Reusing saved session";
  connect();
}
