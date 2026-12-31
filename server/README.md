# Servidor do familiashare

Apresenta os amigos uns aos outros: repassa mensagens pequenas (presença, salas, negociação
WebRTC) entre quem está conectado. Vídeo e áudio vão direto entre os PCs, e nada é guardado.
Roda na Cloudflare (Workers + um Durable Object), no plano gratuito.

O código é [src/index.js](src/index.js); as mensagens estão em
[docs/PROTOCOL.md](../docs/PROTOCOL.md).

## Publicar

Requer Node.js.

```powershell
npm ci
npx wrangler login
npm run deploy
```

O `deploy` mostra o endereço (`https://familiashare.<conta>.workers.dev`). Ele vai em
`defaultServer` ([signaling.go](../internal/signaling/signaling.go)), como
`wss://familiashare.<conta>.workers.dev/ws`. **Mudar o endereço exige que todos atualizem o
app**: quem está em endereços diferentes não se vê.

## Testar

```powershell
npm run dev
```

E em outro terminal, na raiz do projeto:

```powershell
$env:FAMILIASHARE_SERVER = "ws://127.0.0.1:8787/ws"
go test ./internal/signaling ./internal/social
```

## Limite gratuito

São 100 mil pedidos por dia, e cada 20 mensagens recebidas contam como 1 pedido; as
enviadas e os pings do WebSocket não contam. Cada pessoa manda um `ping` por amigo a cada
15 s: 10 pessoas, todas amigas e com o app aberto o dia inteiro, gastam uns 26 mil. O tempo
ligado também cabe: um objeto acordado 24 h usa ~11 mil dos 13 mil GB-s diários.
