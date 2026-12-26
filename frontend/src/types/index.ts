export interface User {
  id: number
  nome: string
  email: string
  tipo: 'fotografo' | 'cliente' | 'admin'
}

/** Tipos de conta que podem ser escolhidos no cadastro. */
export type TipoCadastro = 'cliente' | 'fotografo'

export interface Album {
  ID: number
  Titulo: string
  Descricao: { String: string; Valid: boolean }
  DataEvento: string
  CriadoEm: string
  Ativo: boolean
  IDFotografo: number
  Lote: boolean
  Publico: boolean
  BuscaFacial: boolean
  PrivadoRosto: boolean
  ExigeConvite: boolean
  CapaUrl: { String: string; Valid: boolean }
  ValorAlbum: string
  ValorUnitarioFotografia: string
  ExpiraEm?: { Time: string; Valid: boolean }
}

export interface FotoPublica {
  id: number
  url_baixa: string
  criado_em: string
}

export interface Convite {
  ID: number
  IDAlbum: number
  Email: string
  ExpiresAt: string
  UsedAt: { Time: string; Valid: boolean }
  CriadoEm: string
}

export interface Colaborador {
  ID: number
  IDFotografo: number
  IDAlbum: number
  Nome: string
  Email: string
  CriadoEm: string
}

export interface Cliente {
  ID: number
  IDCliente: number
  IDAlbum: number
  Nome: string
  Email: string
  CriadoEm: string
}

export interface InvitesResponse {
  convites: Convite[]
  fotografos: Colaborador[]
  clientes: Cliente[]
  email_configurado: boolean
}

/** Dados mostrados na página de aceite de convite. */
export interface ConviteInfo {
  email: string
  album_titulo: string
  conta_existente: boolean
  ja_autenticado: boolean
}

/** Resposta da criação de um convite; o link só é devolvido neste momento. */
export interface ConviteCriado {
  convite_id: number
  email: string
  expires_at: string
  email_configurado: boolean
  link: string
}

export interface Foto {
  ID: number
  UrlAlta: string
  UrlBaixa: string
  Descricao: { String: string; Valid: boolean }
  IDFotografo: number
  IDAlbum: number
  ValorUnitario: string
  Ativo: boolean
  CriadoEm: string
  Ordem: number
}

export interface AlbumComFotos {
  album: Album
  fotos: Foto[]
}

export interface AuthResponse {
  // O JWT vai num cookie httpOnly — não é exposto ao JS.
  user: User
}

export type StatusPedido = 'pendente' | 'pago' | 'falhou' | 'estornado'

export interface Pedido {
  ID: number
  IDCliente: number
  IDAlbum: number
  Status: StatusPedido
  ValorTotal: string
  CriadoEm: string
  PagoEm: string | null
}

export interface PedidoResumo extends Omit<Pedido, 'PagoEm'> {
  AlbumTitulo: string
  CapaUrl: { String: string; Valid: boolean }
  TotalFotos: number
}

export interface PedidoFotoInfo {
  ID: number
  IDPedido: number
  IDFotografia: number
  ValorUnitario: string
  UrlBaixa: string
}

/** O que a tela do pedido precisa saber sobre o pagamento. */
export interface PagamentoInfo {
  configurado: boolean
  simulado: boolean
  retorno_ao_site: boolean
  em_aberto: { metodo: string; expira_em: string | null; segundos_restantes: number | null } | null
  motivo_recusa?: string
  /** Por que o pedido não pode mais ser pago (ex.: álbum excluído). */
  bloqueio?: string
}

export interface PedidoDetalhe {
  pedido: Pedido
  album: Album
  fotos: PedidoFotoInfo[]
  pagamento: PagamentoInfo
}

export interface Pix {
  qr_code: string
  qr_code_base64: string
  ticket_url: string
  status: StatusPedido
  expira_em: string
  segundos_restantes: number
}

// Venda: pedido visto pelo fotógrafo dono do álbum. Taxa e líquido vêm vazios
// quando o Mercado Pago não os informou.
export interface Venda extends Omit<Pedido, 'PagoEm'> {
  AlbumTitulo: string
  CapaUrl: { String: string; Valid: boolean }
  ClienteNome: string
  ClienteEmail: string
  TotalFotos: number
  Metodo: string
  ValorTaxa: string
  ValorLiquido: string
  ValorEstornado: string
}

export interface VendasResumo {
  TotalBruto: string
  TotalTaxas: string
  TotalLiquido: string
  TotalEstornado: string
  TotalPendente: string
  TicketMedio: string
  TotalSemTaxa: string
  PedidosPagos: number
  PedidosPendentes: number
  PedidosFalhos: number
  PedidosEstornados: number
  PedidosSemTaxa: number
}

export interface VendasMes {
  Mes: string // AAAA-MM
  Bruto: string
  Estornado: string
  Pedidos: number
}

export interface VendasPainel {
  resumo: VendasResumo
  pedidos: Venda[]
  total: number
  por_mes: VendasMes[]
  top_albuns: { IDAlbum: number; AlbumTitulo: string; Total: string; Pedidos: number }[]
  duplicados: { Quantidade: number; Total: string }
  /** Pedidos que repetem fotos já pagas pelo cliente em outro. */
  sobrepostos: { Pedidos: number[]; Total: string }
}

export interface PagamentoVenda {
  metodo: string
  status: string
  valor_bruto: string
  valor_taxa: string | null
  valor_liquido: string | null
  valor_estornado: string
  criado_em: string
  aprovado_em: string | null
  estornado_em: string | null
  duplicado: boolean
}

export interface VendaDetalhe {
  pedido: Pedido
  album: Album
  cliente: { id: number; nome: string; email: string }
  fotos: PedidoFotoInfo[]
  pagamentos: PagamentoVenda[]
  /** Parte do pedido já paga em outro; "0.00" = nada. */
  valor_sobreposto: string
  /** Comissão da plataforma, já incluída nas taxas. */
  taxa_plataforma: string
}

export interface DownloadLink {
  foto_id: number
  url_baixa: string
  url_download: string
}

export interface FotosPage {
  fotos: Foto[] | FotoPublica[]
  total: number
  offset: number
}

export interface Fotografo {
  id: number
  nome: string
  foto_perfil: { String: string; Valid: boolean } | null
  bio: { String: string; Valid: boolean } | null
}

export interface FotografoPublicoResponse {
  fotografo: Fotografo
  albums: Album[]
}

export interface FotografoPublico {
  ID: number
  Nome: string
  FotoPerfil: { String: string; Valid: boolean }
  Bio: { String: string; Valid: boolean }
  TotalAlbuns: number
}

export interface Perfil {
  id: number
  nome: string
  email: string
  tipo: string
  foto_perfil: { String: string; Valid: boolean } | null
  bio: { String: string; Valid: boolean } | null
}

/** O que qualquer visitante recebe da configuração da plataforma. */
export interface ConfigPublica {
  modo: 'saas' | 'unico'
  nome: string
  descricao: string
  email_contato: string
  logo_url: string
  titulo_inicio: string
  texto_inicio: string
  texto_login: string
  rodape: string
  tem_termos: boolean
  tem_privacidade: boolean
  cadastro_clientes: boolean
  cadastro_fotografos: boolean
  busca_facial: boolean
  tema_claro: boolean
  css: string
}

export interface Plano {
  max_albuns: number // 0 = sem limite
  armazenamento_mb: number // 0 = sem limite
  taxa_fixa: number // centavos
  taxa_percentual: number // centésimos de porcento
}

export interface PlanoInfo {
  premium: boolean
  plano: Plano
  gratis: Plano
  plano_premium: Plano
  premium_preco: string
  premium_a_venda: boolean
  uso: { albuns: number; bytes: number }
  conexao_permitida: boolean
  conta: { mp_user_id: string | number; erro: string; conectada_em: string } | null
  assinatura: {
    status: string
    valor: string
    link?: string
    paga_ate: string | null
    proxima_cobranca: string | null
  } | null
}

/** Configuração completa, só para o administrador. */
export interface ConfigAdmin {
  modo: 'saas' | 'unico'
  nome: string
  descricao: string
  email_contato: string
  logo: string
  cor_destaque: string
  cor_fundo: string
  titulo_inicio: string
  texto_inicio: string
  texto_login: string
  rodape: string
  termos: string
  privacidade: string
  cadastro_clientes: boolean
  cadastro_fotografos: boolean
  busca_facial: boolean
  gratis: Plano
  premium: Plano
  premium_preco: number
}

export interface ResumoAdmin {
  numeros: {
    fotografos: number
    clientes: number
    albuns: number
    fotos: number
    bytes: number
    fotografos_conectados: number
    vendas_30_dias: string
    pedidos_30_dias: number
    comissao_30_dias: string
    comissao_total: string
    assinantes: number
    receita_mensal: string
  }
  integracoes: Record<'pagamentos' | 'modo_teste' | 'simulador' | 'split' | 'webhook' | 'email' | 'rosto' | 'url_publica', boolean>
  retorno_oauth: string
  webhook_url: string
}

export interface UsuarioAdmin {
  id: number
  nome: string
  email: string
  tipo: User['tipo']
  ativo: boolean
  criado_em: string
  albuns: number
  bytes: number
  conectado: boolean
  assinante: boolean
  cortesia_ate: string | null
}

export interface PedidoAdmin {
  id: number
  status: StatusPedido
  total: string
  comissao: string
  album: string
  fotografo: string
  cliente: string
  criado_em: string
}
