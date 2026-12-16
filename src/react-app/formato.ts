// Formatação no padrão brasileiro.

const moeda = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL" });
const numero = new Intl.NumberFormat("pt-BR", { maximumFractionDigits: 2 });

export function formatarMoeda(valor: number | null | undefined): string {
  return valor == null || !Number.isFinite(valor) ? "—" : moeda.format(valor);
}

const moeda4 = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL", minimumFractionDigits: 2, maximumFractionDigits: 4 });

/** Como formatarMoeda, mas mostra até 4 casas quando o valor tem (lances de 4 casas: R$ 27,1950 → "R$ 27,195"). */
export function formatarLance(valor: number | null | undefined): string {
  return valor == null || !Number.isFinite(valor) ? "—" : moeda4.format(valor);
}

export function formatarNumero(valor: number | null | undefined): string {
  return valor == null || !Number.isFinite(valor) ? "—" : numero.format(valor);
}

/** AAAA-MM-DD → DD/MM/AAAA */
export function formatarData(iso: string | null | undefined): string {
  if (!iso) return "—";
  const [a, m, d] = iso.slice(0, 10).split("-");
  return `${d}/${m}/${a}`;
}

const MESES = ["jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"];

/** AAAA-MM-DD → { dia: "06", mes: "nov" } */
export function diaMes(iso: string) {
  const [, m, d] = iso.split("-");
  return { dia: d, mes: MESES[Number(m) - 1] ?? "" };
}

/** AAAA-MM-DD → "12 nov" */
export function formatarDataCurta(iso: string): string {
  const [a, m, d] = iso.split("-").map(Number);
  return new Date(a, m - 1, d)
    .toLocaleDateString("pt-BR", { day: "2-digit", month: "short" })
    .replace(".", "");
}

export function hojeIso(deslocamento = 0): string {
  const d = new Date();
  d.setDate(d.getDate() + deslocamento);
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const dia = String(d.getDate()).padStart(2, "0");
  return `${d.getFullYear()}-${m}-${dia}`;
}

export function formatarTamanho(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1).replace(".", ",")} MB`;
}

/** Texto amigável para quantos dias faltam. */
export function textoPrazo(dias: number): string {
  if (dias === 0) return "Hoje";
  if (dias === 1) return "Amanhã";
  if (dias === -1) return "Ontem";
  if (dias < 0) return `Há ${-dias} dias`;
  return `Em ${dias} dias`;
}

/** Converte valor de input em número (ou null). */
/**
 * Número digitado do jeito brasileiro: "1529,80", "1.529,80", "R$ 1.529,80", "0,5%", "1.500" (mil e quinhentos) ou
 * "1.5". Antes "1.529,80" (com o ponto do milhar) não era entendido: o robô dizia "Informe o lance mínimo" com o
 * campo preenchido.
 */
export function paraNumero(valor: string): number | null {
  let s = String(valor ?? "")
    .replace(/R\$|%|\s|\u00a0/gi, "")
    .trim();
  if (s === "") return null;
  if (s.includes(",")) s = s.replace(/\./g, "").replace(",", ".");
  else if (/^-?\d{1,3}(\.\d{3})+$/.test(s)) s = s.replace(/\./g, "");
  const n = Number(s);
  return Number.isFinite(n) ? n : null;
}

/** "12/11/2026" a partir do datetime do banco (UTC, "AAAA-MM-DD HH:MM:SS"). */
export function dataDoBanco(s?: string | null) {
  if (!s) return "";
  const t = Date.parse(s.includes("T") ? s : `${s.replace(" ", "T")}Z`);
  return Number.isFinite(t) ? new Date(t).toLocaleDateString("pt-BR") : "";
}

