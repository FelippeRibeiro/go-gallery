import api from './client'
import type { AuthResponse, ConviteInfo, TipoCadastro, User } from '../types'

export const register = (nome: string, email: string, senha: string, tipo?: TipoCadastro, codigo?: string) =>
  api.post<AuthResponse>('/auth/register', { nome, email, senha, tipo, codigo }).then((r) => r.data)

export const login = (email: string, senha: string) =>
  api.post<AuthResponse>('/auth/login', { email, senha }).then((r) => r.data)

// Dados do convite; o token vai no corpo para não ficar em logs de acesso.
export const getInvite = (token: string) =>
  api.post<ConviteInfo>('/auth/invite', { token }).then((r) => r.data)

// Conta nova: nome e senha. Conta existente: a senha dela, ou nada se já logado.
export const acceptInvite = (token: string, dados: { nome?: string; senha?: string }) =>
  api
    .post<AuthResponse & { album_id: number }>('/auth/accept-invite', { token, ...dados })
    .then((r) => r.data)

export const forgotPassword = (email: string) =>
  api.post<{ mensagem: string }>('/auth/forgot-password', { email }).then((r) => r.data)

export const resetPassword = (token: string, senha: string) =>
  api.post('/auth/reset-password', { token, senha })

// Decodifica o cookie JWT no servidor e devolve o usuário atual.
export const me = () => api.get<{ user: User }>('/me').then((r) => r.data.user)

// Limpa o cookie de autenticação no servidor.
export const logout = () => api.post('/auth/logout').then((r) => r.data)
