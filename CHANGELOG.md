# Changelog

Mudanças relevantes para quem usa o app. Este arquivo também aparece no app, em
Configurações → Novidades: escreva para os amigos, não para programadores.

Formato baseado em [Keep a Changelog](https://keepachangelog.com/pt-BR/1.1.0/). Versões
seguem 0.x.y: **x** sobe em mudanças relevantes, **y** em ajustes e consertos menores.

## [Não lançado]

## [0.9.0] — 2026-12-30

### Corrigido
- O familiashare voltou a conectar. Agora ele usa um servidor próprio, no lugar do PeerJS,
  que parou de aceitar o app. Todos precisam atualizar para voltar a se ver.

## [0.8.2] — 2026-12-27

### Corrigido
- Regras de conexão alteradas para continuar em conformidade com o PeerJS.

## [0.8.1] — 2026-12-24

### Corrigido
- Assistir a um amigo na segunda tela enquanto você joga ou usa outro programa não faz
  mais a transmissão dele parar depois de 5 minutos. Agora basta o familiashare estar
  aparecendo na tela.

## [0.8.0] — 2026-12-22

### Adicionado
- A transmissão para sozinha quando você esquece a tela ligada: depois de 5 minutos
  sozinho na sala, sem ninguém assistindo com o familiashare aberto na frente, ou com o
  seu app minimizado para a bandeja do sistema. O app avisa quando isso acontece. As três
  opções vêm ligadas, e você pode desligar cada uma em Configurações → Geral.
- Nova opção de bitrate de 4 Mbps nas configurações da transmissão, caso a transmissão
  esteja pesando na sua internet. Ainda deve ter uma qualidade boa (semelhante ou superior
  ao Discord) e vai pesar consideravelmente menos, principalmente em salas com muitas
  pessoas. O padrão continua o mesmo (12 Mbps).

### Alterado
- A transmissão gasta bem menos internet quando a tela está parada.
- Em placas de vídeo AMD, a transmissão começa até 8 segundos mais rápido.
- As configurações ficaram mais enxutas.

### Corrigido
- Ao dar alt-tab num jogo em tela cheia, quem assistia ficava uns 8 segundos com a
  imagem parada. Agora a imagem volta quase na hora.
- Silenciar o Discord (ou outro app) às vezes tirava também o som dos jogos e de outros
  programas da transmissão. Agora só o app escolhido fica de fora.
- Com um app silenciado, o som de programas que tocam em outro fone ou caixa de som não
  ia para a transmissão. Agora vai.
- Em Configurações → Aparência, os temas às vezes ficavam esticados, um por linha, depois
  de abrir as Novidades.

## [0.7.1] — 2026-12-01

### Corrigido
- Se a internet cair ou o PC voltar da suspensão, você e seus amigos voltam a se ver
  online sozinhos em poucos segundos. Quando a conexão caía, às vezes você ficava um ou
  dois minutos offline para todo mundo, mesmo fechando e abrindo o app. Nesse tempo
  ninguém via você online nem quem estava transmitindo na sala. Agora, idealmente, tudo
  deve voltar a funcionar em no máximo 10 segundos.
- Um amigo que abria uma versão antiga do familiashare e depois voltava para a nova podia
  sumir da sua lista de vez. Agora ele continua aparecendo normalmente.
- Uma foto de perfil grande podia derrubar a sua conexão toda vez que um amigo tentava
  vê-la. Ao escolher uma foto em Configurações, ela agora é reduzida até caber. Se a foto
  que você já tem for grande demais, o app avisa para escolher de novo.

### Alterado
- O arquivo de log (em Configurações → Geral → Abrir pasta dos logs) agora guarda só a
  última semana.

## [0.7.0] — 2026-11-24

### Adicionado
- Crie os seus próprios temas em Configurações → Aparência → Criar tema. Os temas que
  você cria podem ter uma imagem de fundo atrás de todo o app.
- Agora você tem uma foto de perfil!
- Depois de atualizar, uma janela mostra as principais novidades da versão.

### Alterado
- O volume que você escolhe para a tela de cada amigo fica salvo e continua igual
  quando você abre o app de novo.

### Segurança
- Ninguém mais consegue se passar por um amigo seu usando o código dele enquanto ele está
  offline. Cada app agora tem uma chave que prova quem é, e o familiashare avisa se
  alguém tentar.

## [0.6.1] — 2026-11-16

### Alterado
- Tema roxo agora é bem mais roxo.
- Os botões principais não têm mais a borda clara nos temas.
- O aviso de código inválido some sozinho depois de alguns segundos ou ao trocar de aba.

## [0.6.0] — 2026-11-16

### Adicionado
- Temas: escolha entre Escuro, Claro, Meia-noite, Roxo, Verde-escuro e Café em
  Configurações → Aparência.

### Alterado
- Quando você está em uma sala e um amigo está em outra, agora aparece o botão para entrar
  na sala dele (ao invés de só poder convidar).
- Ao compartilhar a sua tela, ela também aparece para você na sala.
- Na lista de amigos, quem está na mesma sala pública aparece agrupado.
- Quando alguém começa a compartilhar a tela, você só começa a assistir automaticamente
  quando o familiashare estiver em primeiro plano.

## [0.5.0] — 2026-11-14

### Alterado
- Layout das salas totalmente redesenhado. À esquerda ficam as pessoas da sala e os
  botões; à direita, todas as telas e câmeras ao mesmo tempo, inclusive a sua.

## [0.4.0] — 2026-11-14

### Adicionado
- Compartilhamento de câmera. Dentro de uma sala, ligue sua câmera pelo botão ao lado de
  "Compartilhar tela".
- Clique em qualquer câmera para deixá-la em destaque.
- Agora é possível pedir para entrar na sala pública de alguém que não é seu amigo,
  quando um amigo seu está nela. O dono da sala recebe uma notificação e pode aceitar ou
  recusar.
- Dentro de uma sala, é possível mandar pedido de amizade para quem ainda não é seu amigo.

## [0.3.2] — 2026-11-03

### Adicionado
- Um pequeno aviso na primeira vez que o usuário compartilhar a tela, avisando que é
  possível excluir o áudio de certos aplicativos para evitar eco.

### Alterado
- Ajustes nas notas de atualização.
- Ajustes nos detalhes de transmissão para maior claridade.

## [0.3.1] — 2026-11-03

### Alterado
- Ajustes na barra ao topo do aplicativo e nas cores dos botões.

## [0.3.0] — 2026-11-02

### Adicionado
- Agora o aplicativo tem uma barra própria, com botões de minimizar, maximizar e fechar,
  ao invés de usar a barra padrão do Windows.
- Mudança em algumas cores e posição de botões.

### Alterado
- Agora, quando você está em uma sala particular, seus amigos veem você só como online,
  sem saber que está numa sala.

## [0.2.2] — 2026-11-02

### Alterado
- O app procura atualizações a cada 3 horas e sempre que você volta para a janela (antes
  era só ao abrir e a cada 6 horas).
- Textos mais claros nas configurações.

## [0.2.1] — 2026-11-02

### Adicionado
- Agora é possível ver quem está assistindo sua transmissão.
- O aplicativo avisa quando alguém começa a assistir sua tela.
- Ao fechar a janela, o familiashare continua aberto na barra de tarefas, nos ícones
  escondidos. Você pode alterar isso nas configurações.
- Registro das transmissões, para diagnóstico de erros. Ele fica salvo localmente, ocupa
  no máximo 1 MB.

### Alterado
- Abrir o familiashare quando ele já está aberto traz a janela de volta, em vez de abrir
  uma segunda cópia.

## [0.2.0] — 2026-11-01

### Adicionado
- Menu de configurações.
- Clique em cima do código para copiar.
- As atualizações agora vêm do GitHub.
- Notas de atualização (essas que você está lendo).

## [0.1.0] — 2026-10

### Adicionado
- Lista de amigos.
- Transmissão de tela em salas públicas e particulares.
- Assistir várias telas em grade, com destaque, tela cheia e volume por pessoa.
- Excluir áudio de certos apps na transmissão (ex.: Discord, para evitar eco).
- Atualização automática.

[Não lançado]: https://github.com/vitorbatalha/familiashare/compare/v0.9.0...HEAD
[0.9.0]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.9.0
[0.8.2]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.8.2
[0.8.1]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.8.1
[0.8.0]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.8.0
[0.7.1]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.7.1
[0.7.0]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.7.0
[0.6.1]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.6.1
[0.6.0]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.6.0
[0.5.0]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.5.0
[0.4.0]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.4.0
[0.3.2]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.3.2
[0.3.1]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.3.1
[0.3.0]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.3.0
[0.2.2]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.2.2
[0.2.1]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.2.1
[0.2.0]: https://github.com/vitorbatalha/familiashare/releases/tag/v0.2.0
