// Nicho (ramo do produto) e tipo (material/serviço) de uma licitação a partir do texto do objeto.
// A busca do PNCP não informa nenhum dos dois, então a plataforma lê o objeto: "Aquisição de microcomputadores e
// impressoras" → Equipamentos de informática · Material. É uma leitura do texto (pode errar em objetos genéricos),
// usada nas etiquetas da busca e para sugerir o nicho ao adicionar a licitação no quadro.

/** Sem acento, minúsculo e com espaços simples (para comparar palavras). */
export function normalizarTexto(s: string): string {
  return ` ${s
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, " ")
    .trim()} `;
}

/** Cada nicho com as palavras que o indicam (já sem acento; " x" = começo de palavra, "x " = palavra inteira). */
const NICHOS: { nome: string; palavras: string[] }[] = [
  {
    nome: "Equipamentos de informática",
    palavras: [
      " informatica", " microcomputador", " computador", " notebook", " laptop", " desktop", " impressora", " multifuncional",
      " monitor", " tablet", " servidor de rede", " servidores de rede", " servidor rack", " switch", " roteador", " nobreak", " no break", " estabilizador",
      " tic ", " tecnologia da informacao", " scanner", " teclado", " mouse ", " ssd ", " hd externo", " memoria ram", " toner",
      " cartucho", " wireless", " access point", " pen drive", " webcam", " chromebook", " all in one", " workstation",
    ],
  },
  {
    nome: "Climatização",
    palavras: [" ar condicionado", " ares condicionado", " condicionador", " ar condicionados", " climatizacao", " climatizador", " split", " ventilador", " exaustor", " cortina de ar", " refrigeracao", " btu"],
  },
  {
    nome: "Eletrodomésticos",
    palavras: [
      " eletrodomestico", " geladeira", " refrigerador", " freezer", " bebedouro", " purificador", " micro ondas", " microondas",
      " fogao", " cafeteira", " liquidificador", " lavadora", " maquina de lavar", " frigobar", " forno eletrico", " linha branca", " refis", " refil",
    ],
  },
  {
    nome: "Mobiliário",
    palavras: [" mobiliario", " moveis", " cadeira", " mesa ", " mesas", " armario", " estante", " longarina", " sofa", " gaveteiro", " arquivo de aco", " poltrona"],
  },
  {
    nome: "Material de escritório",
    palavras: [" expediente", " material de escritorio", " materiais de escritorio", " papel a4", " papel sulfite", " resma", " caneta", " lapis", " grampeador", " clips", " envelope", " pasta suspensa", " material de papelaria", " papelaria"],
  },
  {
    nome: "Limpeza e higiene",
    palavras: [" limpeza", " higiene", " higienizacao", " saneante", " detergente", " desinfetante", " sabao", " papel higienico", " papel toalha", " descartave", " copo descartavel", " alcool gel", " vassoura"],
  },
  {
    nome: "Gêneros alimentícios",
    palavras: [" generos alimenticios", " alimenticio", " alimentacao", " alimentos", " merenda", " cafe ", " acucar", " agua mineral", " hortifruti", " carne", " lanche", " refeic", " coffee break", " leite "],
  },
  {
    nome: "Saúde e hospitalar",
    palavras: [" medicamento", " farmac", " hospitalar", " medico", " odontolog", " laboratori", " enfermagem", " cirurgic", " seringa", " luva de procedimento", " ortese", " protese", " insumos de saude", " produtos para saude", " materiais de saude"],
  },
  {
    nome: "Construção e manutenção predial",
    palavras: [" construcao", " obra ", " obras", " reforma", " manutencao predial", " predial", " alvenaria", " cimento", " tinta", " pintura", " hidraulic", " vidracaria", " vidros", " pavimentacao", " engenharia", " edificacao"],
  },
  {
    nome: "Material elétrico",
    palavras: [" material eletrico", " materiais eletricos", " lampada", " luminaria", " cabo eletrico", " fio eletrico", " disjuntor", " iluminacao", " eletrico ", " eletricos"],
  },
  {
    nome: "Ferramentas e equipamentos",
    palavras: [" ferramenta", " furadeira", " parafusadeira", " esmerilhadeira", " rocadeira", " motosserra", " gerador", " compressor", " lavadora de alta pressao", " betoneira"],
  },
  {
    nome: "Veículos e peças",
    palavras: [" veiculo", " automovel", " caminhao", " motocicleta", " onibus", " ambulancia", " pneu", " pecas automotivas", " autopecas", " frota", " oficina mecanica", " lubrificante"],
  },
  {
    nome: "Combustíveis",
    palavras: [" combustivel", " combustiveis", " gasolina", " diesel", " etanol", " gas glp", " gas liquefeito", " arla"],
  },
  {
    nome: "Uniformes e EPI",
    palavras: [" uniforme", " fardamento", " vestuario", " camiseta", " calcado", " botina", " coturno", " epi ", " epis", " equipamento de protecao individual", " jaleco", " capacete"],
  },
  {
    nome: "Audiovisual e eletrônicos",
    palavras: [" audiovisual", " projetor", " televisor", " televisao", " smart tv", " camera", " filmadora", " caixa de som", " microfone", " sonorizacao", " drone", " fotografic", " eletronicos"],
  },
  {
    nome: "Telefonia e comunicação",
    palavras: [" telefonia", " telefone", " celular", " smartphone", " radio comunicador", " radiocomunicacao", " internet", " link de dados", " fibra optica"],
  },
  {
    nome: "Gráfica e impressão",
    palavras: [" grafic", " impressos", " banner", " adesivo", " placa de sinalizacao", " sinalizacao", " cartaz", " folder", " confeccao de carimbo", " carimbo"],
  },
  {
    nome: "Segurança e vigilância",
    palavras: [" vigilancia", " seguranca patrimonial", " cftv", " monitoramento", " alarme", " controle de acesso", " extintor", " brigada"],
  },
  {
    nome: "Material esportivo e lazer",
    palavras: [" esportiv", " bola ", " bolas", " academia", " ginastica", " brinquedo", " playground", " parque infantil"],
  },
  {
    nome: "Material pedagógico e livros",
    palavras: [" pedagogic", " didatic", " livro", " livros", " escolar", " material escolar", " biblioteca"],
  },
  {
    nome: "Copa e cozinha",
    palavras: [" copa ", " cozinha", " utensilio", " panela", " talher", " louca", " garrafa termica", " copa e cozinha"],
  },
  {
    nome: "Agrícola e jardinagem",
    palavras: [" agricola", " jardinagem", " sementes", " mudas", " adubo", " fertilizante", " insumos agricolas", " trator", " rocagem", " paisagismo"],
  },
  {
    nome: "Transporte e frete",
    palavras: [" transporte", " frete", " fretamento", " mudanca"],
  },
];

/** Pontos de um nicho no texto já normalizado (quantas palavras dele aparecem). */
function pontos(texto: string, palavras: string[]) {
  let total = 0;
  for (const p of palavras) if (texto.includes(p)) total++;
  return total;
}

/** Os nichos do objeto (no máximo `limite`, do que mais aparece para o que menos aparece). */
export function nichosDoObjeto(objeto: string, limite = 2): string[] {
  // "Mão de obra" não é obra de construção.
  const texto = normalizarTexto(objeto).replace(/ mao de obra/g, " ");
  return NICHOS.map((n, ordem) => ({ nome: n.nome, pontos: pontos(texto, n.palavras), ordem }))
    .filter((n) => n.pontos > 0)
    .sort((a, b) => b.pontos - a.pontos || a.ordem - b.ordem)
    .slice(0, limite)
    .map((n) => n.nome);
}

export type TipoObjeto = "Material" | "Serviço" | "Material e serviço" | "";

const SINAIS_SERVICO = [
  " prestacao de servico", " prestacao dos servico", " servico de", " servicos de", " servico continuado", " servicos continuados",
  " servicos comuns", " servicos especializados", " manutencao", " locacao", " execucao de obra", " execucao de servico", " obra ", " obras",
  " reforma", " instalacao", " conservacao", " vigilancia", " transporte", " frete", " assessoria", " consultoria", " mao de obra",
  " capacitacao", " treinamento", " curso ", " organizacao de evento", " eventos", " dedetizacao", " limpeza e conservacao", " seguro ",
  " auditoria", " hospedagem", " agenciamento", " gerenciamento", " licenciamento", " subscricao", " suporte tecnico", " outsourcing",
];

const SINAIS_MATERIAL = [
  " aquisicao", " compra de", " compra ", " fornecimento de", " fornecimento parcelado", " materiais", " material ", " equipamento",
  " bens ", " bens permanentes", " insumos", " generos", " pecas", " produtos", " mobiliario", " medicamento", " eventual aquisicao",
];

/** Material, serviço ou os dois, pelo texto do objeto ("" quando o texto não diz). */
export function tipoDoObjeto(objeto: string): TipoObjeto {
  const texto = normalizarTexto(objeto);
  const servico = SINAIS_SERVICO.some((s) => texto.includes(s));
  // "Fornecimento de mão de obra", "locação de equipamentos": é serviço, mesmo citando material.
  const soServico = / fornecimento de mao de obra| locacao de (equipamento|veiculo|maquina|impressora)/.test(texto);
  const material = !soServico && SINAIS_MATERIAL.some((s) => texto.includes(s));
  if (servico && material) {
    // "Aquisição de ..., incluindo instalação/garantia": a compra é o principal; a instalação vem junto.
    const compraPrincipal = /^ (aquisicao|compra|fornecimento|registro de precos para (a )?(eventual |futura )?(aquisicao|compra))/.test(texto);
    const servicoPrincipal = /^ (contratacao de (empresa )?(especializada )?(para |na )?(a )?(prestacao|execucao|manutencao|locacao|servico))|^ (prestacao|execucao|servico|manutencao|locacao)/.test(texto);
    if (compraPrincipal && !servicoPrincipal && !/ (prestacao|contratacao) de servico| servicos de/.test(texto)) return "Material";
    if (servicoPrincipal && !/ fornecimento de (pecas|materia|equipamento|insumo)| com fornecimento| fornecimento e instalacao/.test(texto)) return "Serviço";
    return "Material e serviço";
  }
  if (servico) return "Serviço";
  if (material) return "Material";
  return "";
}
