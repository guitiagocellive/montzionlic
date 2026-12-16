# Montzion Licitações

Plataforma interna de gestão de licitações. Roda inteira na Cloudflare:

- **Cloudflare Workers** com [Hono](https://hono.dev) — API em `src/worker`
- **Cloudflare D1** (SQLite) — banco de dados, migrações em `migrations/`
- **React + Vite** — telas em `src/react-app`, servidas pelo próprio Worker

## O que já existe

- **Primeiro acesso:** na primeira vez que o site abre, ele pede para criar o administrador.
  Depois disso essa tela some.
- **Login com e-mail e senha:** senhas guardadas com PBKDF2-SHA256 (nunca em texto puro),
  sessão em cookie `HttpOnly` válida por 30 dias.
- **Senha errada não bloqueia:** o usuário pode tentar de novo quantas vezes precisar.
- **Equipe (só administradores):** adicionar pessoas com senha provisória, mudar perfil
  (Administrador/Membro), desativar/reativar e redefinir senha.
- **Senha provisória:** quem recebe uma senha provisória é obrigado a criar a própria no primeiro acesso.
- **Minha conta:** cada pessoa pode trocar a própria senha.

Não existe cadastro público: só um administrador adiciona pessoas.

## Layout

- **Menu horizontal (balão no topo):** escolhe a área — Visão geral, Licitações, Pós-ganho, Financeiro,
  Documentação. No celular, a barra rola de lado.
- **Menu lateral (cápsula):** as funções da área escolhida, incluindo o **painel daquela área** (Licitações e
  Pós-ganho). No celular, vira uma cápsula fixa embaixo.
- **Topo:** tema claro/escuro, sino de notificações, configurações (engrenagem) e menu da conta.

**Carregando:** enquanto busca dados (do servidor, do Compras.gov.br pelo aplicativo ou do PNCP), cada tela mostra
um esqueleto — blocos cinza que pulsam no formato do que vai aparecer (`src/react-app/components/Esqueleto.tsx`;
`<Carregando tipo="pagina|quadro|cartoes|tabela|linhas|kpis" />`). Nada de "nenhum resultado" antes da hora:
Disputas, Acompanhamento, busca do PNCP e Visão geral só mostram o vazio depois que a leitura terminou. Respeita a
preferência "reduzir movimento" do sistema.

## Configurações (engrenagem)

- **Meu perfil:** foto, nome, cargo e cor no time.
- **Aparência:** modo claro, escuro ou automático; tema claro (Céu, Lavanda, Neve, Orquídea ou Rubi) e tema escuro
  (Oceano, Grafite, Floresta ou Ameixa). Barras com efeito de vidro fosco. Novas paletas ficam em `estilos.css`
  (`[data-paleta="..."]`) e na lista `TEMAS_CLAROS`/`TEMAS_ESCUROS` de `src/shared/tipos.ts`.
- **Empresas** (admin): uma ou mais empresas participantes, cada uma com logo (e marca d'água opcional),
  dados cadastrais e representante legal (nome, CPF, RG, cargo).
- **Margens e prazos** (admin): margem de lucro, impostos e validade padrão das licitações novas.
- **Alertas** (admin): com quantos dias de antecedência avisar sessões, entregas e atas.
- **Propostas** (admin): biblioteca de declarações e condições (já vem com as declarações usuais; as marcadas
  entram em toda proposta nova), contas bancárias (de uma empresa ou de todas) e modelos do Word.
- **Certificado digital** (admin): cadastro do certificado A1 (.pfx/.p12 + senha), validade e troca.
  O .pfx é aberto no navegador: a senha não é enviada nem guardada. A chave fica criptografada com o
  segredo `CHAVE_CERTIFICADO` do Worker e nunca volta para o navegador.
  Quem pode assinar é definido em Equipe e acessos → **Assinatura digital** (Editar = pode assinar).
  O sistema avisa 30 dias antes do certificado vencer.
- **Equipe e acessos** (admin): convite por link (uso único, com validade), perfil, cor e acesso por
  área (sem acesso / ver / editar). O servidor bloqueia o que a pessoa não pode ver ou editar.

## Notificações e alertas

- O sino mostra avisos de sessões próximas, sessões sem orçamento, entregas e atas vencendo,
  licitação ganha, responsável atribuído e novo membro. Também pode avisar pelo navegador.
- O servidor confere de hora em hora (cron do Worker) e também quando alguém abre o sino.
- A tela **Alertas** mostra tudo o que precisa de atenção agora.

## Módulos

**Seção 1 — Licitações (antes de ganhar)**
- **Quadro Kanban** com as etapas Para estudar → Para fazer → Orçamento → Boa colocação → Perdidas / Ganhas
  (arrastar e soltar; nomes das etapas em `src/shared/negocio.ts`).
- **Ficha da licitação** na ordem do trabalho: Itens → Orçamento → Proposta → Resultado, e Arquivos.
- **Quadro atualizado pelo Compras.gov.br** (no aplicativo, com a conta gov.br conectada): uma vez por dia, ao abrir
  o Quadro, o aplicativo lê o resultado das licitações cuja sessão já aconteceu e que ainda não fecharam (e pela
  pílula "Atualizado hoje às…" a qualquer hora). Grava só o que mudou, mostra a colocação e a marca "mudou hoje"
  no card, manda o resumo para o sino da equipe e sugere "Mover para Ganhas/Perdidas?" quando todos os itens
  fecharam (sem mover sozinho). Pausa durante disputas com lances acontecendo e continua depois.
- **Orçamento automático:** preço de venda = custo com frete ÷ (1 − impostos − lucro).
- **Análise de empresas:** Licitações → Análise de empresas (como no Siga Pregão). Digite o CNPJ de um concorrente (ou
  o seu) e o período (últimos 12 meses por padrão): cadastro (razão social, cidade, porte, CNAE, se pode licitar),
  **vitórias** (itens vencidos, licitações, órgãos, cancelados), **valores** (homologado, compras diretas e registrado
  em atas), **vitórias por modalidade**, mapa e gráfico por mês, produtos que mais vence, órgãos que mais compram dela
  (com nome), estados e a lista dos itens vencidos com link para o PNCP. Fonte: resultados oficiais do PNCP (todas as
  plataformas que publicam lá) e cadastro de fornecedores do Compras.gov.br; a base aberta só traz as vitórias
  (disputas perdidas, desclassificações e inabilitações não são publicadas).
- **Análise de empresas — penalidades e participações:** a Visão geral mostra as **penalidades** do CNPJ (inidôneos do
  TCU, CNIA/CNJ, CEIS e CNEP) pela Consulta Consolidada de Pessoa Jurídica do TCU (pública, sem chave). A aba
  **Participações e desclassificações** mostra participações, vitórias × derrotas, valor disputado × vencido,
  desclassificações, inabilitações e os **motivos**, nas licitações em que a sua empresa também participou: os dados
  abertos do governo só têm as vitórias, então o aplicativo monta uma **base própria** (`propostas_compras`) lendo
  devagar (1 leitura a cada 4 s, nunca durante disputa com robô) a tela pública "Todas as propostas" dessas licitações
  (`desktop/coletor_propostas.go`, rotas em `src/worker/rotas/analiseEmpresas.ts`).
- **Inteligência de mercado:** Licitações → Inteligência de mercado (no estilo da Análise de Mercado do Siga Pregão).
  Ao digitar, aparecem **sugestões** do catálogo oficial do governo; o período já vem nos **últimos 12 meses** (atalhos
  3/6/24 meses ou datas no calendário). Mostra o **mapa do Brasil** (marca que mais vence em cada estado, ou volume de
  compras), o valor total homologado e os **ângulos de análise**: **Correspondências** (as compras encontradas, com
  órgão, vencedor, marca e preço), **Estados**, **Marcas** (e os modelos mais vencedores) e **Empresas** (com CNPJ),
  por vitórias ou valor homologado e com o preço unitário mediano. Clicar num estado (no mapa ou na lista) filtra
  marcas, empresas e correspondências. Cada lista baixa em CSV. Ao lado do mapa, o **gráfico do valor homologado por
  mês** (meses recentes "em consolidação") e o valor total. O bloco "Como os números são calculados" explica por que
  outras plataformas podem mostrar valores diferentes (busca por palavra solta, participantes em vez de vencedores,
  outras plataformas de compra).
  - Fonte: dados abertos do Compras.gov.br (pesquisa de preços), grátis e sem login; entram as compras feitas pelo
    Compras.gov.br (federal e estados/municípios que usam). O servidor só repassa e guarda as respostas por 12 h; a
    soma é feita no navegador (cabe no plano grátis). Analisa até 20 mil itens (os mais recentes) por pesquisa.
  - A marca é digitada pelo fornecedor; a plataforma padroniza (tira modelos, códigos e palavras do produto) e preços
    absurdos (mais de 50× o típico) ficam de fora. Mapa dos estados: `public/dados/mapa-brasil.json` (svg-maps de
    Victor Cazanave, licença CC BY 4.0). O catálogo de produtos fica em `public/dados/pdms.json`
    (atualizar com `python3 -I scripts/baixar-pdms.py public/dados/pdms.json`).
- **Buscar licitações (PNCP):** Licitações → Buscar licitações, no formato do Siga Pregão. Barra compacta: a **lupa**
  fica recolhida e se abre ao clicar (busca por palavra: notebook, uniforme…), os campos **Nº da licitação** e
  **UASG ou CNPJ do órgão** ficam abertos, a **data da sessão** (hoje, amanhã, 3/7/15/30 dias ou datas) e o botão da
  **Pesquisa avançada**, que abre num cartão animado com palavras-chave separadas por ";", período, tipo de item
  (material/serviço), situação, estados, municípios (lista do IBGE), portais de compra, modalidades, modo de disputa,
  órgão, faixa de valor e outros filtros (exclusiva ME/EPP, excluir ou só registro de preço, esfera). Ordena por
  publicação, sessão mais próxima ou relevância.
  - Cada resultado mostra sessão (com aviso de "hoje"/"amanhã"), UASG, valor estimado, SRP, modo de disputa e os links
    para o **PNCP** e para o **portal da disputa** (Compras.gov.br, BLL, BNC, Licitações-e, Portal de Compras
    Públicas…), direto na licitação quando o PNCP informa.
  - Prévia do PDF dentro da plataforma também no celular; .zip mostra o que tem dentro. A prévia dos arquivos na ficha
    da licitação usa o mesmo leitor.
  - O card é criado em "Para estudar" com os dados, os itens escolhidos e **todos os arquivos** anexados.
  - Filtros que o PNCP não faz (data da sessão, plataforma, UASG, CNPJ, nº, vários municípios) são aplicados aqui depois de
    baixar até 3.000 resultados por consulta; a tela avisa quando é preciso afinar a busca.
  - A pesquisa sai do navegador; só o download dos arquivos passa pelo servidor (`/api/pncp/arquivo`).
- **Acompanhamento** (Licitações → Acompanhamento, pelo aplicativo do Windows), no mesmo desenho do Compras.gov.br e
  separado do quadro:
  - **Lista de participações** (filtro Em andamento / Propostas / Disputa / Seleção de fornecedores / Finalizadas), cada
    uma com modalidade e número, UASG - órgão, objeto, etapa e etiquetas: **Chance boa** (até o 4º lugar), **média**
    (5º a 8º), **baixa** (9º em diante), **Convocado**, **Pregoeiro falou com você**.
  - **Janela da compra** (pop-up): etapas (Propostas → Disputa → Seleção de fornecedores → Remanescentes) e os itens com
    situação, colocação ("3º de 21"), chance e convocações; botão **Ver item**; mensagens da compra.
  - **Ver item**: **Minha proposta** (classificação, declarações ME/EPP, UF, chat com envio de mensagem, proposta com
    valor proposta/ofertado/negociado unitário e total, quantidade, marca e modelo, anexos, diligências, recursos e
    lances) e **Todas as propostas** (empresas em ordem; a seta abre o chat dela com o pregoeiro, a proposta, os anexos
    para baixar e as diligências; botão "Conferir anexos das empresas à sua frente").
  - **Anexos só com convocação** e depois de marcar **"Ciente"** (como na tela oficial); diligência e recursos só quando
    o prazo está aberto. Toda ação pede confirmação.
  - Avisos (convocações, situação da proposta, mensagens do pregoeiro) também vão para o **sino** da equipe.
  - **Cadastrar proposta** (botão no topo e, nas compras em fase de propostas, dentro da janela da compra): informa
    UASG, modalidade, número e ano; aceita as **declarações** (texto oficial, ME/EPP, programa de integridade e equidade
    de gênero quando exigidos) e cadastra, altera ou exclui a **proposta de cada item** (valor unitário ou desconto,
    quantidade, marca e modelo para materiais; anexo quando o item exige). Cada envio pede confirmação.
  - **Depois de Cadastrar** (janela de cadastro e cadastro com um clique): deu certo → a janela fecha e aparece o card
    **"Licitação cadastrada com sucesso"** com o que acabou de ir (valor, quantidade, marca/modelo, total), quantos
    itens ainda faltam ("Cadastrar os outros itens" reabre a janela) e o prazo para alterar. Deu erro → a janela fica
    aberta e o card **"Não deu certo"** mostra o motivo em português e a mensagem do Compras de cada item recusado,
    com "Voltar e corrigir" e "Tentar de novo" (`ResultadoProposta.tsx`). Em Cadastradas o card aparece por cima e a
    licitação continua aberta. O que a pessoa digita não é trocado quando o orçamento do quadro chega depois.
  - **Cadastradas** (proposta enviada, sessão ainda fechada): a janela da licitação segue a tela "Cadastrar propostas"
    do Compras.gov.br — data limite, endereço do fornecedor, termo/declarações (com a sanfona ME/EPP) e os itens com
    quantidade solicitada, unidade, valor estimado, o seu valor, descrição detalhada, valor unitário, valor total,
    marca e modelo. Licitação de **grupo** mostra o grupo (nº de itens, valor estimado total e situação: não
    cadastrada, incompleta ou cadastrada) com os itens dentro. Dá para alterar, cadastrar o que falta e excluir
    (`PropostaCadastrada.tsx`).
  - **Itens com a sua proposta** (app 3.1.45+): o cadastro e Cadastradas leem a lista da tela "Cadastrar propostas"
    (`itens/aguardando-abertura-sessao-publica`, e a de cada grupo), que traz valor, quantidade, marca e modelo já
    cadastrados. Com o aplicativo antigo, a tela avisa para atualizar (e mostra a lixeira em todos os itens). As listas
    são lidas página por página até o fim (o Compras devolve de 20 em 20, mesmo pedindo mais).
  - **Quantidade e valor de referência pela licitação**: quando o Compras não manda, vêm dos dados abertos oficiais da
    própria compra (`/mercado/itens-compra`, pelo código de 17 dígitos) ou, se ela ainda não estiver lá, do PNCP.
  - **Grupos**: número negativo é sempre grupo (o Compras às vezes não manda `isGrupo`). Na busca de licitações, com o
    aplicativo conectado, os itens do mesmo grupo aparecem num bloco ("Grupo 1 · 3 itens"), porque o PNCP não informa
    grupo. Lixeira por item e por grupo em Cadastradas.
  - **Anexos**: se o Compras não entrega o arquivo pelo nome guardado ("No message available"), a plataforma tenta os
    outros identificadores que ele mandou (id/sequencial) e, se nada der, explica o erro com "Tentar de novo".
  - **Rápido**: o aplicativo consulta o Compras.gov.br direto com a sessão do gov.br (`desktop/direto.go`); a página
    oficial só gera o captcha, um por vez e só nas telas que exigem (ele aprende quais são). A página da plataforma só
    baixa o painel de novo quando algo muda (versão).
  - O aplicativo relê a lista a cada 3 minutos (10 por página, como a tela oficial, que responde 206) e lê na hora a
    compra que você abre. Só aceita endereços de fornecedor de uma **lista fechada** (`desktop/compras_acesso.go`, com
    teste), no máximo 40 consultas por minuto.
  Código: `desktop/acompanhamento.go`, `desktop/compras_acesso.go`, `src/shared/acompanhamento.ts`,
  `src/react-app/pages/licitacoes/Acompanhamento.tsx`, `src/react-app/pages/licitacoes/ItemCompras.tsx`.
- **Cadastro de proposta no Compras.gov.br** (pelo aplicativo do Windows), por três caminhos:
  - **Busca por número + UASG** (Acompanhamento → "Cadastrar proposta"): procura no PNCP (o link do Compras.gov.br
    que o PNCP guarda traz a chave da compra) e, se não achar, testa direto no Compras.gov.br as modalidades
    pregão/dispensa/concorrência deste ano e do anterior. Lista as compras; clicar abre a janela de cadastro.
  - **Um clique pelo quadro** (botão "Cadastrar" no card e faixa na ficha): acha a compra (link guardado ou número +
    UASG), casa os itens do Compras.gov.br com os da licitação pelo número e preenche marca e modelo (produto cotado).
    **Valor = valor de referência do órgão** (o lance mínimo só vale na disputa). Referência **sigilosa** (até
    homologar) ou **não informada**: calcula pelo orçamento (preço de venda com lucro e impostos da licitação) ou usa o
    valor da aba Proposta; se o Compras.gov.br não mostra mas o edital (PNCP) trouxe, usa o do edital. Marca só os
    viáveis: sem valor, custo com impostos acima da referência ou "não participar" ficam desmarcados com aviso. Mostra
    a tabela para conferir, pede confirmação e envia item por item; guarda o link da compra na licitação.
  - **Busca de licitações**: resultado/ficha do PNCP de compra do Compras.gov.br ganha "Cadastrar proposta".
  - A janela de cadastro (pela busca ou pelo Acompanhamento) usa a mesma regra: o valor já vem com a referência, e
    sigiloso/não informado é calculado pelo orçamento quando a mesma compra está no quadro.
  - Declarações como na tela oficial: aceite, ME/EPP, programa de integridade e equidade de gênero (Sim/Não e, se
    Sim, o nível da lista oficial `GET /comprasnet-fase-externa/v1/enums`). Antes de aceitar, o Compras.gov.br não
    mostra os itens ("Usuário não é vinculado..."), e a janela pede as declarações primeiro.
  - Código: `src/react-app/pages/licitacoes/comprasCadastro.ts`, `CadastroProposta.tsx`, `CadastroUmClique.tsx`.
- **Disputas / robô de lances** (Licitações → Disputas): o robô roda **dentro do aplicativo do Windows**
  (`desktop/motor.go`), não na página — continua dando lances mesmo com a página fechada.
  - **Login como no Siga Pregão:** "Entrar com gov.br" abre uma janela direto no login de fornecedor do gov.br
    (o mesmo do botão "Entrar com Gov.br" do Compras.gov.br). Quando o gov.br devolve para o Compras.gov.br, a
    janela some e o aplicativo entra sozinho na sala de disputa (lê o menu da Área de Trabalho e abre o item da
    sala). A página mostra os passos (login, sala de disputa, buscando disputas). A senha e o certificado não
    passam pela plataforma.
  - **Tempo real:** o aplicativo conecta no mesmo canal da sala oficial (STOMP sobre WebSocket em
    `/comprasnet-websocket/socket/websocket`, tópicos `/topic/compra/{chave}` e
    `/topic/disputa/fornec/{chave}/{cnpj}`) e recebe cada lance novo na hora. A cada aviso o robô decide e já
    envia o lance direto ao Compras.gov.br (no simulador, ~1 ms depois do lance do concorrente; na vida real soma
    o tempo da internet). Um tique de 100 ms cuida do cronômetro (10 segundos finais).
  - **Sessão:** o token fica na janela escondida do Compras.gov.br; o aplicativo lê, usa nos pedidos diretos e,
    se vencer sem a sala renovar, renova (`/comprasnet-usuario/v2/sessao/fornecedor/retoken`). Se o pedido
    direto falhar, usa a própria janela por 5 min. Sem o tempo real, cai para consultas (0,5 s nos segundos
    finais com robô ligado).
  - **Lista:** só compras em disputa (fora revogadas, anuladas, desertas, fracassadas e fase 4); sem item em
    disputa agora vão para "Sem disputa agora". A lista é pedida com o captcha invisível da própria sala.
  - **Página:** lê o painel do aplicativo (no próprio computador, sem ir ao Compras.gov.br), manda a configuração
    de cada item (lance mínimo, desconto, 4 casas, "Não aguardar") e registra os lances na plataforma
    (`/api/robo`). Mostra "Tempo real"/"Consultando" e o tempo do último lance.
  - Regra igual em `src/shared/robo.ts` e `desktop/regra.go` (com testes em `desktop/regra_test.go`):
    **espera os 10 segundos finais (a opção "Não esperar os últimos 10 segundos para cobrir" cobre na hora)**; se
    dá para ser 1º acima do mínimo, cobre o melhor lance; se não dá, busca a **melhor colocação possível** pela lista
    de melhores lances da sala (`lances/por-participante`, mantida em dia a cada 2 s quando faltam até 45 s):
    cobre por 1 centavo o concorrente mais barato que ainda está acima do mínimo (ex.: 1º 500, 2º 800, nós 1.000,
    mínimo 700 → 799,99). O mínimo é só o limite: **nunca vai direto ao mínimo** sem saber a classificação.
  - **Aberto-fechado (3.1.46/3.1.47):** a compra é reconhecida pelo modo de disputa dos dados abertos
    (`/api/mercado/compra?chave=` → `1.1_consultarContratacoes_PNCP_14133_Id`, mandado ao aplicativo junto com a
    configuração), pela lista ou por um item no encerramento aleatório (AL) ou na etapa fechada (AF/LF). Nesse modo
    o "Ganhar tempo" dá lugar a **"Lutar pelo 1º lugar"**: desmarcado (padrão), na etapa aberta o robô fica atrás do
    1º, até 5% acima dele (vão à fechada o 1º e quem estiver até 10% acima), e quando sai da faixa volta para 4%
    acima (`vaga-fechada`); se o mínimo não deixa, busca ficar entre os 3 melhores. Marcado, disputa o 1º lugar.
    A página mostra o modo ("Disputa aberta", "Disputa aberta e fechada") e o item de grupo como GRUPO, com os itens
    de dentro dele (quais são pelo Compras, descrição e quantidade pelos dados abertos).
  - **Robustez na reta final (3.1.52):** o motor do robô é um só por aplicativo (`motorDoApp` em `desktop/ponte.go`):
    a ponte religada (a ligação com o navegador caiu e voltou) continua com ele — sessão, lista, lances e
    classificação —, com 20 s de tolerância para reencontrar as janelas; antes cada religação criava outro motor e o
    antigo seguia rodando. O motivo da queda vai para o registro. Nos 10 s depois de um lance aceito, o "nosso lance" é
    no máximo o valor aceito (`usarLanceAceito`: leituras atrasadas faziam o robô repetir o lance). O token é renovado
    faltando 90 s para vencer (uma renovação por vez) e um lance com 401 renova e é reenviado na hora. O lance espera no
    máximo 3 s e não é reenviado pela janela depois de uma falha de rede. Captchas: estoque de 1 + 1 por item perto do
    fim (até 6, `estoqueCaptchas`), gerado sem pausa na reta final, e no máximo 2 leituras da classificação ao mesmo
    tempo (testes em `desktop/melhorias_robo_test.go`).
  - **Endereços com `/api` (3.1.49, `desktop/compras_api.go`):** em 01/12/2026 o Compras.gov.br passou a servir as
    APIs com `/api` depois do serviço (`/comprasnet-fase-externa/api/v1/...`, idem disputa, mensagem, usuário,
    consultas); o endereço antigo responde 404 em HTML. O código continua escrevendo a forma antiga e `caminhoAPI`
    troca na saída (pedido direto, scripts na janela do Compras, renovação do token); a lista de permitidos aceita as
    duas formas. Se a forma em uso der 404 em HTML e a outra responder, o aplicativo troca sozinho.
  - **Grupo (3.1.48, `desktop/grupo.go`):** como na sala oficial, o lance é dado em cada item do grupo
    (`POST .../itens/{item}/lances` com a fase do grupo) e o valor do grupo é a soma de unitário × quantidade. O
    aplicativo lê os itens em `/comprasnet-disputa/v1/compras/{compra}/itens/em-disputa/{grupo}/itens-grupo` (sem
    captcha; a cada 15 s, 2 s na reta final) e os avisos de subitem do tempo real ficam com o grupo. A tela mostra cada
    item com lance mínimo e desconto e o resumo do grupo. O robô decide pelo total (mesma regra de um item, com mínimo
    do grupo = Σ mínimo × quantidade) e reparte a redução começando pelo item com mais folga (`distribuirReducao`),
    nunca abaixo do mínimo de cada item. Se o total que o Compras mostra não bate com a soma dos itens, não dá lance. **Valores que não batem** (nosso abaixo do melhor, sem situação — visto em item de
    grupo): o robô não dá lance (`conferir-valores`) e o diagnóstico mostra os campos de valor como vieram.
- **Datas** sempre pelo calendário da plataforma (`components/Calendario.tsx`): data única ou período início–fim
  com atalhos; o campo `Campo type="date"` já usa o calendário.
- **Fornecedores** por nicho, com WhatsApp, site e catálogo.
- **Calendário** e **Painel** com números reais.

- **Proposta comercial:** na aba Proposta de cada licitação você escolhe a **empresa participante**, o **banco**,
  preenche nº da contratação, nº da proposta, data, validade, prazo de entrega e garantia, ajusta produto, marca e
  valor de cada item, marca as **declarações** e acrescenta declarações **só daquela licitação**. Tudo fica salvo
  sozinho naquela licitação. O PDF sai completo (logo em todas as páginas, dados da empresa, banco, representante,
  itens, total por extenso, condições, declarações, local/data e assinatura). Também gera em Word com os **seus
  modelos** (.docx): campos entre chaves, ex.: `{orgao}`; tabela de itens com `{#itens}` … `{/itens}`; declarações
  com `{#declaracoes}{titulo} {texto}{/declaracoes}` e condições com `{#condicoes}{texto}{/condicoes}`.
  Modelo de exemplo em `public/modelos/modelo-proposta.docx`.
- **De onde a proposta puxa cada item:** a descrição e a marca vêm do **produto cotado** (campo "Descritivo do
  produto" da cotação; sem descritivo, o nome do produto). O produto é o marcado **"Usar na proposta"** no Orçamento
  ou, sem marcação, o mais barato. O valor vem do **lance final** registrado no Resultado; sem lance, do preço de
  venda da cotação. Se a cotação ou o lance mudam depois, a proposta se atualiza; o que foi digitado à mão na
  proposta fica (com um botão para voltar ao automático). Um lance novo no Resultado sempre entra na proposta.
- **Assinar documentos** (Documentação → Assinar documentos): envie um ou vários PDFs (declarações, contratos,
  atas, ofícios…), escolha a página e o lugar do carimbo em cada um e assine com o certificado A1 da empresa. O PDF
  assinado é baixado na hora e fica guardado na lista da página (ver, baixar, excluir, procurar) ou, se preferir,
  direto numa licitação, na categoria escolhida. A página também lista o que foi assinado dentro das licitações e dos
  empenhos. Precisa da permissão "Assinatura digital" (editar) para assinar.
- **Criar documentos** (Documentação → Criar documentos): declarações, ofícios e cartas em PDF com o logo e os dados
  da empresa. Preencha título e texto (botões colocam campos como `{empresa}`, `{cnpj}`, `{representante}`, `{cpf}` e,
  com uma licitação escolhida, `{orgao}`, `{licitacao}`, `{objeto}`), ou comece de uma declaração da biblioteca. Local
  (padrão "Brasília/DF"), data de hoje e assinatura do responsável legal entram sozinhos. Mesmos modelos visuais da
  proposta, pré-visualização, baixar, assinar com o certificado (vai para "Assinar documentos" ou para a licitação) e
  guardar na licitação. O rascunho fica salvo no navegador.
- **Modelos do PDF da proposta:** Clássico, Moderno (faixa colorida, dados em colunas, tabela listrada), Timbrado
  (dados da empresa no cabeçalho e rodapé, letra serifada), Compacto (letra menor, cabe em menos páginas) e Simples
  (preto e branco com grade, para imprimir), cada um em 8 cores. A empresa tem o modelo/cor padrão (Configurações →
  Empresas) e cada proposta pode trocar na aba Proposta. "Pré-visualizar" mostra o PDF antes de salvar e permite
  trocar o modelo e a cor ali mesmo.
- **Proposta em PDF e assinatura digital:** a plataforma monta a proposta em Word (seus modelos) ou em PDF
  (com logo, itens, total por extenso, condições e declaração). Também dá para enviar um PDF pronto (por exemplo,
  o Word que você ajustou e converteu). Na hora de assinar, abre a página do PDF e você **clica onde o carimbo
  "Assinado digitalmente" deve ficar**. A assinatura usa o **certificado A1 da empresa** (padrão ICP-Brasil/PAdES,
  conferível em validar.iti.gov.br) e o arquivo aparece com o selo na plataforma.
  - **Funciona no plano grátis da Cloudflare:** montar o Word/PDF e preparar o PDF rodam no navegador; o servidor
    só assina o resumo (hash) do PDF com a chave guardada, o que leva cerca de 2 ms.
- **Resultado da disputa:** por item (ganho, perdido, cancelado), colocação, nosso lance, vencedor,
  valor vencedor e motivo da perda.
- **Comentários e histórico** em cada licitação e empenho, com menção (@) que gera notificação.

**Seção 2 — Pós-ganho**
- Ao mover uma licitação para **Ganhas**, o card aparece sozinho no quadro de **Empenhos e entregas**,
  já com os itens e o produto mais barato cotado.
- **Itens do empenho:** "Adicionar itens ganhos" lista só os itens ganhos da licitação e mostra o que já foi
  empenhado em outros empenhos (vários empenhos por licitação, comum em registro de preço).
- **Empenho de licitação de antes da plataforma:** em "Novo empenho", escolha "Licitação de antes da plataforma",
  preencha órgão, número, UASG, objeto e o empenho; a licitação é criada já como Ganha e os itens são preenchidos
  à mão.
- Etapas: Aguardando empenho → Empenho recebido → Material comprado → Aguardando entrega →
  Entrega realizada → Solicitar atestado → Concluído.
- Prazo de entrega calculado em dias corridos ou úteis; itens ganhos com lucro; dados de faturamento;
  arquivos do empenho.
- **Atas vigentes** com vigência, alerta de vencimento, prazo e produtos registrados.
- **Saldo das atas automático:** no empenho, escolha a ata e o item da ata; o saldo é descontado
  sozinho e o sistema não deixa empenhar acima do saldo. Alerta quando o saldo passa de 80% do registrado.

**Ficha da licitação**
- Duas colunas: à esquerda os **dados principais** (sessão ou reabertura, órgão, UASG, registro de preço,
  modalidade, portal, valor, responsável, objeto — editar abre numa janela) e a contagem dos itens; à direita o
  próximo passo e as abas Itens, Orçamento, Proposta, Resultado e Arquivos (com o botão "Documentos de
  habilitação", que junta os documentos da aba Documentação num .zip, salva no computador e anexa à licitação).
- **Resultado por item:** ganho, acompanhando, perdido ou cancelado. Em "Ganhamos" (ou ao arrastar para Ganhas)
  abre "Quais itens ganhamos?": só os itens ganhos vão para o empenho, já com o valor final.
- **Próximo passo** da etapa com botões: "Vamos participar" / "Não vamos participar", "Ir para Orçamento",
  "Ficamos bem colocados", "Ganhamos" / "Perdemos" (pede o motivo).
- Em **Boa colocação**: acompanhar ou não, colocação, situação da disputa e **reabertura da sessão** (data e
  hora) — a reabertura entra no calendário e gera alerta.

**Financeiro** (permissão própria: Equipe e acessos → Financeiro)
- Vendido (empenhado), impostos, custo dos produtos, frete e despesas, **lucro líquido** e margem no período.
- Situação dos recebimentos: ganho aguardando empenho, **a faturar**, **a receber** e recebido no período.
- Por mês, por órgão e tabela de empenhos com lucro de cada um; exportação em CSV.
- No empenho (aba Faturamento): nota fiscal, data da nota, data do pagamento, valor recebido, frete e despesas.

**Documentação e relatórios**
- **Documentos de habilitação:** separados como na Lei 14.133/2021 (jurídica, fiscal/social/trabalhista,
  econômico-financeira, técnica e outros), por empresa, com validade, arquivo e alerta antes de vencer.
  **Baixar tudo (zip)** ou por seção, com uma pasta por habilitação e os vencidos marcados no nome.
- **Relatórios:** taxa de sucesso, resultados por mês, motivos de perda, concorrentes que mais ganham,
  desempenho por órgão, nicho e modalidade, empenhado e lucro no período; exportação em CSV.

## Aplicativo para Windows

Em **Configurações → Aplicativo** (ou no menu da conta → "Baixar o aplicativo") cada pessoa baixa o
`Montzion-Instalador.exe`. Ao abrir, ele instala o Montzion na pasta do usuário (sem pedir administrador), cria
atalhos na área de trabalho e no menu Iniciar, registra em "Aplicativos instalados" (para desinstalar) e abre o
Montzion num **programa próprio**: uma janela do Windows com nome e ícone do Montzion e o motor WebView2 da Microsoft
dentro (o mesmo do Edge, que já vem no Windows 10 e 11), sem barra de endereço, sem abas e com os dados guardados em
`%LOCALAPPDATA%\Montzion\Dados`. Links para outros sites (PNCP, portais) abrem no navegador padrão; a janela do
Compras.gov.br do robô de lances também é uma janela própria. Abrir o atalho de novo só traz a janela para a frente.
Se o Windows não tiver o WebView2, o aplicativo avisa uma vez (com o link de download gratuito da Microsoft) e abre
no modo aplicativo do Edge/Chrome. Código em `desktop/janela_windows.go` (chamadas diretas ao Windows, sem
bibliotecas externas; o `WebView2Loader.dll` da Microsoft vai embutido, licença em `desktop/recursos`). Registro de
erros em `%LOCALAPPDATA%\Montzion\montzion.log`. O instalador ainda não tem
assinatura digital de código, então o Windows mostra "O Windows protegeu o computador" na primeira vez
(Mais informações → Executar assim mesmo).

**Links compartilhados abrem no aplicativo.** O Montzion registra no Windows o endereço `montzion://` (chave
`HKCU\Software\Classes\montzion`, refeita a cada abertura e apagada ao desinstalar). Quando alguém abre no navegador
do Windows o link de uma licitação compartilhada (`/licitacoes/buscar?pncp=…`), a página oferece "Abrir no aplicativo
Montzion" e chama `montzion://abrir?caminho=<página>`; o Windows abre o Montzion com esse endereço. Se o Montzion já
estiver aberto, a segunda abertura entrega a página pela mesma trava que impede abrir dois (porta local 47811) e a
janela aberta navega até ela e vem para a frente. Só caminhos da própria plataforma são aceitos (`desktop/link.go`). A
escolha (perguntar, aplicativo ou navegador) fica no navegador e muda em Configurações → Aplicativo.

Dentro do aplicativo, Configurações → Aplicativo não oferece baixar de novo: mostra a **versão instalada** e o botão
**Verificar atualização**, que compara com `public/downloads/versao.json` e, se houver versão nova, mostra as novidades
e o botão para baixar. Ao gerar um instalador novo, suba a versão em `desktop/comum.go` **e** em
`public/downloads/versao.json` (com as novidades); o teste `go test ./...` em `desktop/` falha se as duas forem diferentes.

Para gerar de novo depois de mudar algo em `desktop/` (precisa de Go 1.22+ e Python 3):

```bash
./desktop/build.sh
```

O arquivo sai em `public/downloads/Montzion-Instalador.exe` e é publicado junto com o site.

## Aplicativo para Mac

`public/downloads/Montzion-Mac.zip` traz o **Montzion.app** universal (chip Apple e Intel, macOS 11+). O Mac não tem
WebView2: o Montzion.app abre a plataforma numa janela do **Google Chrome** (ou Edge, Brave, Chromium) em modo
aplicativo, sem barra de endereço, com um perfil só do Montzion (`~/Library/Application Support/Montzion/Navegador`,
separado do Chrome da pessoa) e a porta de controle local (`--remote-debugging-port`). A ponte do robô é a mesma do
Windows (`desktop/app_navegador.go`): a plataforma recebe `window.montzionApp` (com `sistema: "mac"`) e a função do
robô; a janela do Compras.gov.br abre como outra janela do mesmo Chrome e vai para o Dock (minimizada) depois do login;
o Chrome abre sem frear janelas minimizadas, para o robô seguir com ela no Dock. Links da plataforma que
abririam janela nova (target=_blank, window.open) não viram outra janela do Chrome (`janelaNovaDaPlataforma`):
página da plataforma abre na própria janela, site de fora vai para o navegador padrão (`open`); janelas do
gov.br/Compras.gov.br e arquivos (blob:) continuam abrindo. Nas janelas do gov.br/Compras, pop-ups e
formulários que abririam janela nova abrem na própria janela (`scriptPopupsCompras`, como o Windows faz com a janela
do Compras): o portal abre a sala de disputa assim ("Você está sendo redirecionado…") e o Chrome bloqueia pop-up
aberto por script. Os scripts das páginas precisam de `Page.enable` na sessão para valer nas próximas páginas. Fechar a janela da plataforma fecha o
Montzion (e a janela do gov.br).

**Navegador próprio (3.1.55, `desktop/navegador_mac.go`):** o robô precisa da porta de controle e o Google não
deixa ligá-la no Chrome normal da pessoa; o Chrome separado aparecia no Dock como um segundo Chrome igual. Agora, na
primeira abertura, o Montzion baixa uma vez o "Chrome for Testing" oficial (storage.googleapis.com, versão fixa em
`versaoNavegadorProprio`, ~200 MB, num processo separado `--preparar-navegador`), troca nome e ícone para os do
Montzion (`plutil`, `app.icns`, sem os `InfoPlist.strings` traduzidos), assina de novo (`codesign --deep -s -`) e
testa (abre escondido e roda uma página) antes de usar. Fica em `NavegadorApp.noindex` (fora do Spotlight), com
perfil `PerfilMontzion`. Até ficar pronto, ou se falhar (macOS 12 ou mais antigo, sem internet), segue com o
Chrome/Edge instalado. Subir `versaoNavegadorProprio` de tempos em tempos: a nova é baixada por trás.
Desde a 3.1.59 ele abre com `--test-type=gpu` (única forma de tirar a faixa "Chrome for Testing…"). O script
`montzion-abrir` como programa principal do pacote (3.1.60–3.1.61) foi retirado na 3.1.62: em Macs de verdade o
navegador deixou de abrir pelo Montzion. Se o navegador próprio não abrir, o Montzion abre pelo Chrome/Edge instalado
(janela própria, com o robô) em vez de uma aba do navegador padrão, e o próprio é preparado de novo depois de 24 h;
o que o navegador escreveu na saída de erros vai para `navegador-erros.log` e as últimas linhas para o registro.

**Janela própria do Mac (3.1.65, `desktop/webkit_darwin.go`):** o Montzion.app passa a ser um aplicativo comum do Mac
(sem `LSUIElement`), com janela do AppKit e o WebKit do sistema (o motor do Safari), sem Chrome: um ícone só no Dock,
menus (Editar com copiar/colar, Visualizar com recarregar e a janela do gov.br), downloads para Transferências,
envio de arquivos, alertas e confirmações da página. Feito em Go puro com `purego/objc` (compila no Linux). A ponte do
robô é a mesma do Windows: `cdp_nativo.go` emula os comandos do protocolo do DevTools que ela usa (janelas, scripts,
avaliação com `callAsyncJavaScript`, função da página por `WKScriptMessageHandler` e rede por um script que observa
fetch/XMLHttpRequest) — testado com a ponte inteira sobre um motor falso (`cdp_nativo_test.go`). A janela do
Compras.gov.br some depois do login e continua trabalhando (`inactiveSchedulingPolicy = none` e sem App Nap). Se a
janela do Mac cair 2 vezes em 1 hora, ou o macOS for anterior ao 11, o Montzion volta ao modo navegador e mostra o
diagnóstico. O modo navegador (Chrome) abaixo fica só como reserva; o navegador baixado e os perfis antigos são
apagados depois de alguns minutos com a janela do Mac funcionando.

**Instalação e atualização (3.1.61):** `build_mac.sh` gera também `Montzion-Mac.dmg` (ISO 9660 com Rock Ridge, feito
com `xorrisofs`: Montzion.app + atalho "Aplicativos"). `build.sh` e `build_mac.sh` gravam o SHA-256 dos downloads em
`versao.json` (`windowsSha256`, `macSha256`, via `hash_versao.py`). O botão **Atualizar agora** (Configurações ›
Aplicativo) chama `atualizarApp` na ponte (`desktop/atualizar_app.go`): baixa o arquivo, confere o SHA-256 e troca a
versão — no Mac, descompacta ao lado do Montzion.app, confere versão e `codesign --verify`, troca as pastas, apaga a
antiga e reabre; no Windows, roda o instalador baixado (ele fecha, instala e reabre). Baixado pelo próprio aplicativo,
o arquivo não ganha a marca de quarentena: a versão nova abre sem pedir a liberação de novo.

`desktop/main_darwin.go`: instala-se como qualquer aplicativo do Mac, arrastando para a pasta Aplicativos. Aberto de
fora dela, explica isso ("Mostrar no Finder" abre Transferências e Aplicativos) ou abre assim mesmo. Ele não se copia
sozinho: as versões 3.1.49–3.1.50 faziam isso (com `ditto`, e para `~/Applications` se `/Applications` falhasse),
deixavam dois Montzion no Mac e a abertura da cópia nova falhava; rodando de `/Applications`, a 3.1.51 apaga
`~/Applications/Montzion.app` e `Montzion.app.novo` que sobraram. O Montzion.app só dispara e sai (sem ícone no Dock,
`LSUIElement`); quem fica rodando é uma cópia em segundo plano (`--fundo`, com o número do processo em
`montzion.pid`), para que clicar de novo no ícone traga a janela aberta para a frente.

Nada fica rodando sem janela: a abertura pergunta ao Montzion aberto (porta local 47811) e ele responde
`ok <versão> <pid>` só se mostrou a janela; sem resposta, com `falha` ou com outra versão, ela pede para ele fechar,
encerra à força se não sair e também encerra aberturas antigas presas (processos `montzion` do usuário). O processo
em segundo plano fecha antes qualquer Chrome que tenha sobrado com o perfil do Montzion (senão o Chrome novo entregaria
a janela a ele e fecharia na hora), sai se o navegador fechar logo ao abrir ou não responder em 60 s (encerrando o grupo
de processos dele) e, encerrado pelo sistema (SIGTERM), fecha o Chrome junto. As caixas de mensagem vêm para a frente e
somem sozinhas em 2 minutos; a abertura sai em no máximo 3 minutos. O "Encerrar" comum do Monitor de Atividade não
fecha o Montzion (é um pedido do sistema que só aplicativos com janela própria recebem); "Forçar Encerramento" fecha.
Sem Chrome/Edge, avisa e abre a plataforma no navegador padrão (sem o robô). Registro em
`~/Library/Application Support/Montzion/montzion.log`. Os links `montzion://` só abrem o aplicativo (o caminho da
página chega ao Mac por evento do sistema, que o programa em Go não lê).

Sem a conta paga de desenvolvedor da Apple, o aplicativo leva só a assinatura **ad-hoc** (gratuita): na primeira vez,
o Mac avisa que não pode verificar o aplicativo e a pessoa libera em Ajustes do Sistema → Privacidade e Segurança →
"Abrir mesmo assim" (passo a passo na página Configurações → Aplicativo, com o que fazer se o Montzion não abrir). A seção do Mac só aparece quando
`public/downloads/versao.json` tem `"mac": "<versão>"`; a verificação de atualização do Mac compara com esse campo.

Para gerar (Go 1.22+, Python 3 e o [rcodesign](https://github.com/indygreg/apple-platform-rs) para a assinatura
ad-hoc do pacote):

```bash
./desktop/build_mac.sh
```

Para testar o fluxo do Mac em Linux (Chromium + plataforma local): `MONTZION_NAVEGADOR=/caminho/chromium
MONTZION_ENDERECO=http://localhost:5173 MONTZION_COMPRAS=http://127.0.0.1:8899 go run ./desktop`.

## Publicar na Cloudflare

Tudo pelo painel da Cloudflare, sem linha de comando:

1. **Ativar o R2 (arquivos):** no menu, *R2 Object Storage* → ativar o plano grátis (a Cloudflare pede um
   cartão, mas não cobra dentro do limite grátis). Não precisa criar o bucket: o deploy cria sozinho.
2. **Criar o Worker a partir do GitHub:** *Workers & Pages → Create → Import a repository* → escolha
   este repositório.
   - Nome do projeto: `montzionlic` (precisa ser igual ao `name` do `wrangler.jsonc`)
   - Build command: `npm run build`
   - Deploy command: `npm run deploy:ci`
   - Ramo (branch) de produção: o ramo principal do repositório
   No primeiro deploy o banco D1 `montzionlic-db` e o bucket `montzionlic-arquivos` são criados sozinhos,
   e as tabelas do banco são aplicadas.
3. **Plano do Worker:** o plano grátis atende. O trabalho pesado (montar propostas, preparar PDFs, ler o
   certificado) roda no navegador de quem usa.
4. **Ativar a assinatura digital:** no Worker, *Settings → Variables and Secrets → Add*, tipo **Secret**,
   nome `CHAVE_CERTIFICADO` e, como valor, um texto longo e aleatório (40+ letras e números misturados).
   Guarde esse valor só lá: se ele mudar, é preciso cadastrar o certificado de novo.
5. **Domínio montzion.com.br:**
   - Na Cloudflare: *Add a domain* → `montzion.com.br` → plano Free. Confira se os registros **MX** e **TXT**
     do Google (e-mail) foram importados.
   - No Registro.br: em *DNS → Alterar servidores DNS*, coloque os dois servidores que a Cloudflare mostrar.
     A troca leva de alguns minutos a algumas horas.
   - Quando o domínio aparecer como *Active* na Cloudflare: no Worker, *Settings → Domains & Routes → Add →
     Custom domain* → `montzion.com.br` (e, se quiser, `www.montzion.com.br`). Se a Cloudflare avisar que já
     existe um registro para o domínio (o site antigo), apague esse registro A e tente de novo.
6. **Logo após o primeiro deploy**, abra o site e crie o administrador na tela de primeiro acesso.

A partir daí, cada push no ramo de produção publica sozinho.

## Rodar no computador

```bash
npm install
npm run db:migrate:local
npm run dev
```

Para testar a assinatura no computador, crie um arquivo `.dev.vars` (não vai para o Git) com
`CHAVE_CERTIFICADO="um-texto-longo-e-aleatorio"`.

Abra http://localhost:5173.

## Comandos

| Comando | O que faz |
| --- | --- |
| `npm run dev` | Roda localmente com banco de teste |
| `npm run build` | Confere os tipos e gera a versão de produção |
| `npm run db:migrate:local` | Aplica as migrações no banco local |
| `npm run db:migrate:remote` | Aplica as migrações no banco da Cloudflare |
| `npm run deploy` | Build + migrações + publicação (pelo seu computador) |
| `ESTADO=/pasta npm run dev` | Roda com um banco local separado (para testar do zero) |
| `npm run cf-typegen` | Regenera os tipos depois de mudar o `wrangler.jsonc` |
