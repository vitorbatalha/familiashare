# Arquitetura

O familiashare é um único `.exe` em Go. A interface é uma página HTML/JS rodando no
WebView2 (o Edge embutido no Windows); todo o resto — captura, codificação, transmissão,
sinalização e integração com o Windows — fica em Go.

```mermaid
flowchart LR
    subgraph exe["familiashare.exe"]
        UI["ui/index.html<br/>(WebView2)"]
        Main["cmd/familiashare<br/>janela + bindings"]
        Social["internal/social<br/>amigos, salas"]
        Sig["internal/signaling<br/>mensagens"]
        Stream["internal/stream<br/>WebRTC (Pion)"]
        Audio["internal/audio<br/>WASAPI loopback"]
        FF["internal/ffmpeg<br/>FFmpeg embutido"]
    end
    UI <-- "go*() / onGo()" --> Main
    Main --> Social
    Social <--> Sig
    Social --> Stream
    Stream --> FF
    Stream --> Audio
    Sig <-- "wss" --> Server[("server/<br/>Cloudflare")]
    Stream <-- "WebRTC (P2P)" --> Friends(["amigos"])
```

## Pacotes

| Pacote | Responsabilidade |
|---|---|
| [`cmd/familiashare`](../cmd/familiashare) | `main`: pasta de dados, log, janela WebView2, e as funções que a página chama (`bindings.go`). Modos de desenvolvimento (`devmodes.go`, `bench.go`). |
| [`ui`](../ui) | A interface inteira (`index.html`), embutida no `.exe`. Também é quem **assiste** (o WebRTC do navegador recebe e decodifica o vídeo). |
| [`internal/social`](../internal/social) | Amigos, presença, salas e quem pode assistir quem. Não sabe nada de rede: recebe mensagens e envia por uma interface (testável com uma sinalização falsa). |
| [`internal/signaling`](../internal/signaling) | Conexão com o servidor e o formato das mensagens ([PROTOCOL.md](PROTOCOL.md)). |
| [`server`](../server) | O servidor de sinalização (Cloudflare Workers): só repassa mensagens entre quem está conectado. Publicação em [server/README.md](../server/README.md). |
| [`internal/stream`](../internal/stream) | O lado de quem **transmite**: escolhe o encoder, roda o FFmpeg, e envia o vídeo/áudio por WebRTC (Pion) a cada espectador. |
| [`internal/audio`](../internal/audio) | Captura o áudio do PC com WASAPI *process loopback*, excluindo apps escolhidos. |
| [`internal/ffmpeg`](../internal/ffmpeg) | O FFmpeg embutido (comprimido com zstd), extraído na primeira execução. |
| [`internal/capture`](../internal/capture) | Lista monitores e qual GPU cuida de cada um (DXGI). |
| [`internal/config`](../internal/config) | `config.json` (código, nome, amigos, ajustes) e migração de versões antigas. |
| [`internal/update`](../internal/update) | Procura e aplica atualizações (GitHub Releases). |
| [`internal/changelog`](../internal/changelog) | Lê o `CHANGELOG.md` embutido para a tela de Novidades. |
| [`internal/winapi`](../internal/winapi) | Chamadas diretas ao Windows: COM, janela (incluindo a barra de título própria, em `frame.go`), DPI, prioridade de processo/GPU, ícone perto do relógio e instância única. |
| [`internal/applog`](../internal/applog) | Log em disco para diagnóstico: tamanho limitado e filtro de dados pessoais. |

## Caminho do vídeo

```mermaid
flowchart LR
    DDA["ddagrab<br/>(Desktop Duplication)"] -- "textura D3D11" --> ENC["encoder da GPU<br/>NVENC / AMF / QSV"]
    ENC -- "RTP (UDP local)" --> FWD["forwarder<br/>(Go)"]
    FWD -- "pacer" --> P1["espectador 1"]
    FWD --> P2["espectador 2"]
```

1. **Captura e codificação no FFmpeg.** O filtro `ddagrab` captura o monitor direto na
   GPU e entrega a textura ao encoder da mesma GPU sem passar pela memória do PC
   (*zero-copy*). Quando não dá (escala para resolução menor, encoder de software, GPU
   diferente), o caminho é `hwdownload → scale → nv12` na CPU.
2. **Um encoder para todos.** O FFmpeg empacota em RTP e manda para uma porta UDP local. O
   `forwarder` lê esses pacotes uma vez e repassa a cada espectador, reescrevendo número
   de sequência e timestamp (cada conexão começa do zero).
3. **Pacer.** Quadros-chave chegam em rajadas grandes; o *pacer* (token bucket a 3× o
   bitrate) espalha os pacotes para não estourar buffers de roteador.
4. **Quadro-chave sob demanda.** Quem começa a assistir (ou perde pacotes que o NACK não
   recupera; o Pion guarda os últimos 8192) pede um quadro-chave por RTCP (PLI/FIR). O
   FFmpeg não aceita esse pedido com o encoder rodando, mas sempre começa com um
   quadro-chave: o Host reinicia o FFmpeg (~0,2 s de imagem parada para quem já
   assistia), no máximo uma vez a cada 3 s. O navegador repete o pedido até a imagem
   chegar; as repetições no primeiro segundo são ignoradas. Fora isso, um quadro-chave de
   segurança a cada 10 s. Antes era um a cada 2 s, sempre; numa tela parada eles eram
   ~70% do tráfego.

O áudio segue o mesmo caminho: WASAPI → PCM → FFmpeg (Opus 256 kbps estéreo) → RTP.

Desde a 0.5.0 quem entra numa sala assiste sozinho a todas as telas e câmeras (a pessoa
clica para parar). Por isso o upload de quem transmite é, na prática, o bitrate vezes o
número de pessoas na sala (menos as que pararam de assistir).

### Escolha do encoder

`candidatePipelines` ([pipeline.go](../internal/stream/pipeline.go)) monta a lista em
ordem de preferência — encoder da GPU do monitor com zero-copy primeiro, depois as outras
GPUs, depois Media Foundation e por fim x264/CPU — e o app usa o primeiro que conseguir
produzir quadros. O bitrate "auto" é `largura × altura × fps × 0,2` (×0,75 em AV1), entre
8 e 60 Mbps.

## Câmera

A câmera (0.4.0) **não** usa o caminho acima: a página captura com `getUserMedia` e envia
pelo WebRTC do próprio WebView2, uma conexão por espectador (sem som, 720p, até 2,5 Mbps).
Assim não há um segundo FFmpeg/encoder e a transmissão de tela fica igual. O Go só repassa
a sinalização (`cam-*`, ver [PROTOCOL.md](PROTOCOL.md)) entre membros da mesma sala e guarda
a câmera escolhida (pelo nome; os ids mudam a cada abertura). A permissão é dada sem
perguntar (`--use-fake-ui-for-media-stream`), porque a porta local muda a cada abertura e o
"lembrar" do navegador não serviria.

## Áudio sem um app (ex.: Discord)

O Windows permite capturar o áudio **de uma árvore de processos** (incluindo ou
excluindo). Como só dá para excluir uma árvore por captura, quando há apps excluídos o app
faz o contrário: abre uma captura *incluindo* cada app que tem sessão de áudio e não foi
excluído, e mistura tudo. Sem exclusões, é uma captura única excluindo o próprio
familiashare (para quem assiste ao mesmo tempo não retransmitir o som). A decisão está em
`planTargets` ([engine.go](../internal/audio/engine.go)) e é refeita periodicamente,
conforme apps abrem e fecham.

## Interface ↔ Go

A página chama funções Go expostas pelo WebView2 (`goStartShare(...)`, `goJoin(...)`, ...;
lista em [bindings.go](../cmd/familiashare/bindings.go)), que retornam Promises. O Go
avisa a página chamando `window.onGo(evento)` — mudanças de estado, ofertas WebRTC
recebidas, avisos. A página é servida por um servidor HTTP local (em vez de `file://`) para
o WebRTC funcionar.

## Atualização

O build de release grava a versão (`0.x.y`) no programa. Ao abrir, a cada 3 h e quando a janela volta ao primeiro plano, o app
consulta a API do GitHub pelo último release (pré-lançamentos, como o do FFmpeg, ficam de
fora) e, se for mais novo, avisa. Ao atualizar, baixa o `familiashare.exe` do release,
confere tamanho e SHA-256 com o que o GitHub informa, renomeia o `.exe` atual para `.old`
(o Windows deixa renomear um programa em uso), coloca o novo no lugar e reinicia.

Até a 0.1.2 a atualização vinha de um link do Google Drive: o app lia uma etiqueta
`FAMILIASHARE-BUILD:aaaammdd-hhmmss` no fim do arquivo publicado. O build ainda anexa essa
etiqueta para que essas versões antigas atualizem para a 0.2.0 pelo Drive; depois que
todos estiverem na 0.2+, ela pode sair do `build.ps1`.

As novidades mostradas em Configurações vêm do próprio `CHANGELOG.md`, embutido no
`.exe` e lido por [`internal/changelog`](../internal/changelog/changelog.go).

## Lições aprendidas

Coisas que custaram caro para descobrir; leia antes de mexer nessas partes.

- **AMF e quadros-chave.** O AMF ignora `-force_key_frames` sem `-forced_idr 1` e gera um
  único IDR — quem entra depois fica com tela preta. NVENC usa `-forced-idr` (com hífen).
  Há teste de regressão.
- **Media Foundation** com `-hw_encoding 1` falha em várias máquinas; usamos sem.
- **`scale_d3d11`** está quebrado nesta versão do FFmpeg; a escala é feita na CPU.
- **Prioridade da GPU.** Com um jogo ocupando a GPU, o encoder atrasa. O FFmpeg recebe
  prioridade alta de agendamento na GPU (`D3DKMTSetProcessSchedulingPriorityClass`).
- **Callbacks COM e o coletor de lixo.** Objetos Go passados como callback para o Windows
  (ativação do áudio) precisam ficar referenciados (`keepHandlers`), senão o GC os libera
  e o app fecha sozinho.
- **Processos filhos.** O FFmpeg roda dentro de um *Job object* que o Windows encerra junto
  com o app, mesmo se ele fechar de repente.
- **Servidor de terceiros muda sem avisar.** Até a 0.8.2 o app usava o servidor público do
  PeerJS, imitando chamadas dele. Em 27 e 30/12/2026 ele passou a recusar as nossas
  mensagens, e ninguém conectava. Por isso existe o `server/`.
- **H.264 na AMD sem cópia não funciona.** O `h264_amf` recusa a textura BGRA do ddagrab
  (`SubmitInput() failed with error 18`, AMF_DIRECTX_FAILED), em RX 7600 e RX 9070; o
  `av1_amf` e o `hevc_amf` aceitam. Nenhum conversor na GPU resolveu (`scale_d3d11`,
  `vpp_amf`, `hwmap` falham), e a captura da própria AMD (`vsrc_amf`) não desenha o
  cursor. Por isso H.264 na AMD vai direto pelo caminho via CPU (~20% de um núcleo
  contra ~4% sem cópia).
- **Número de processo reaproveitado.** O "pai" de um processo (Toolhelp) é só um número, e
  o Windows reaproveita números de processos que fecharam. O Update.exe abre o Discord e
  fecha; um jogo aberto depois podia herdar o número e parecer pai do Discord, ficando
  fora da captura ao silenciar o Discord. `parentOf` (audio/procs.go) só aceita um pai que
  começou antes do filho. As sessões de áudio agora vêm de todos os dispositivos de saída
  ativos, não só do padrão. Os "sons do sistema" (sessão sem processo) continuam fora
  quando há apps silenciados: não há árvore de processos para incluir.
- **FFmpeg que sai precisa ser percebido na hora.** No alt-tab de um jogo em tela cheia o
  ddagrab perde o acesso à tela (`AcquireNextFrame failed: 887a0026`) e o FFmpeg sai. O
  app só percebia pelo prazo de leitura do UDP (8 s), e quem assistia ficava 8 s com a
  imagem parada; agora a porta é fechada quando o processo termina (~0,2 s), e o mesmo
  pipeline é tentado de novo por ~5 s enquanto a tela termina de trocar de modo.
- **Conexão zumbi com o servidor.** Depois de a rede cair ou o PC dormir, o WebSocket pode
  continuar parecendo aberto sem entregar nada: a pessoa some para os amigos e eles para
  ela, sem aviso. Por isso há prazo de leitura renovado por *ping/pong* e a conexão é
  refeita quando o relógio pula (volta da suspensão).
- **Áudio no WebView2** começa mudo sem `--autoplay-policy=no-user-gesture-required`, e
  ao reanexar uma track o elemento `<video>` volta a ficar mudo.
- **Câmera começando borrada.** O WebRTC do navegador começa em ~300 kbps e reduz a
  resolução até a banda subir. Quem mostra a câmera acrescenta `x-google-start-bitrate` na
  resposta recebida e usa `degradationPreference: maintain-resolution`: a imagem já abre em
  720p.
