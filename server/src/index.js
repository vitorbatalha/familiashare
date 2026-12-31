// Servidor de sinalização do familiashare (Cloudflare Workers + Durable Objects).
//
// Só apresenta os amigos uns aos outros: cada app mantém uma conexão WebSocket com o seu
// código, e o servidor repassa mensagens pequenas entre quem está conectado (presença,
// salas, negociação WebRTC). Vídeo e áudio vão direto entre os PCs. Nada é guardado.
//
// O protocolo está em docs/PROTOCOL.md; o lado do app, em internal/signaling.

import { DurableObject } from "cloudflare:workers";

const ID = /^telau-[a-z0-9]{8}$/;
const TOKEN = /^[a-z0-9]{8,64}$/;
const KINDS = new Set(["OFFER", "ANSWER", "CANDIDATE"]);

const MAX_MESSAGE = 64 * 1024; // caracteres; a maior mensagem do app é a foto (~18 KB)
const MAX_PEOPLE = 100; // conexões ao mesmo tempo
const MAX_PER_IP = 10; // pessoas na mesma casa
const BURST = 400; // mensagens de uma vez (entrar numa sala cheia gera dezenas)
const PER_SECOND = 30; // e depois, por segundo

const OPEN = 1; // WebSocket.readyState

export default {
  async fetch(req, env) {
    const url = new URL(req.url);
    if (url.pathname !== "/ws") return new Response("familiashare", { status: url.pathname === "/" ? 200 : 404 });
    if (req.headers.get("Upgrade")?.toLowerCase() !== "websocket") return new Response("só WebSocket", { status: 426 });
    // o app não manda Origin; um site aberto no navegador de alguém sempre manda
    if (req.headers.has("Origin")) return new Response("não permitido", { status: 403 });
    if (!ID.test(req.headers.get("X-Id") ?? "") || !TOKEN.test(req.headers.get("X-Token") ?? "")) {
      return new Response("código ou token inválido", { status: 400 });
    }
    // todos no mesmo objeto: é ele que sabe quem está conectado
    return env.HUB.get(env.HUB.idFromName("familiashare")).fetch(req);
  },
};

export class Hub extends DurableObject {
  budgets = new WeakMap(); // conexão → { left, at }: limite de mensagens

  fetch(req) {
    const id = req.headers.get("X-Id");
    const token = req.headers.get("X-Token");
    const ip = req.headers.get("CF-Connecting-IP") ?? "";
    const others = this.ctx.getWebSockets().filter((ws) => ws.readyState === OPEN);
    const mine = this.connection(id);

    if (!mine) {
      const sameIp = others.filter((ws) => ws.deserializeAttachment()?.ip === ip).length;
      if (others.length >= MAX_PEOPLE || sameIp >= MAX_PER_IP) return new Response("cheio", { status: 503 });
    }

    const [client, server] = Object.values(new WebSocketPair());
    if (mine && mine.deserializeAttachment().token !== token) {
      // outra pessoa (ou outra instalação) está usando este código
      server.accept();
      server.send(JSON.stringify({ type: "ID-TAKEN" }));
      server.close(1000, "código em uso");
      return new Response(null, { status: 101, webSocket: client });
    }
    if (mine) {
      // mesma instalação voltando (a conexão velha caiu sem avisar): a nova assume na hora
      mine.send(JSON.stringify({ type: "ID-TAKEOVER" }));
      mine.close(1000, "assumido por outra conexão");
    }
    // com hibernação, o objeto dorme entre as mensagens sem derrubar as conexões
    this.ctx.acceptWebSocket(server, [id]);
    server.serializeAttachment({ id, token, ip });
    server.send(JSON.stringify({ type: "OPEN" }));
    return new Response(null, { status: 101, webSocket: client });
  }

  // connection é a conexão aberta de id (undefined = offline).
  connection(id) {
    return this.ctx.getWebSockets(id).find((ws) => ws.readyState === OPEN);
  }

  webSocketMessage(ws, data) {
    if (!this.allow(ws)) return ws.close(1008, "mensagens demais");
    if (typeof data !== "string" || data.length > MAX_MESSAGE) return ws.close(1009, "mensagem grande demais");
    let m;
    try {
      m = JSON.parse(data);
    } catch {
      return ws.close(1007, "JSON inválido");
    }
    if (!KINDS.has(m?.type) || !ID.test(m.dst ?? "")) return; // tipo desconhecido: ignora
    // quem enviou é sempre o dono desta conexão, nunca o que a mensagem diz
    const { id } = ws.deserializeAttachment();
    const to = this.connection(m.dst);
    if (to) to.send(JSON.stringify({ type: m.type, src: id, dst: m.dst, payload: m.payload }));
    else ws.send(JSON.stringify({ type: "EXPIRE", src: m.dst, dst: id })); // está offline
  }

  webSocketClose(ws, code) {
    try {
      ws.close(code === 1005 || code === 1006 ? 1000 : code);
    } catch {
      // já estava fechada
    }
  }

  webSocketError() {}

  // allow desconta uma mensagem do limite da conexão (recomeça cheio se o objeto dormiu).
  allow(ws) {
    const now = Date.now();
    const b = this.budgets.get(ws) ?? { left: BURST, at: now };
    b.left = Math.min(BURST, b.left + ((now - b.at) / 1000) * PER_SECOND) - 1;
    b.at = now;
    this.budgets.set(ws, b);
    return b.left >= 0;
  }
}
