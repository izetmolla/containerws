import ApiService from "@/lib/network"

export const CFZT_BASE = "/cfzerotrust"
export const CFZT_STATUS_KEY = "cfzerotrust-status"

export type ProbeTarget = {
  name?: string
  host: string
  port?: number
}

export type IncludeSubnet = {
  address: string
  description?: string
}

export type ProbeResult = {
  target: ProbeTarget
  address?: string
  reachable: boolean
  via_warp: boolean
  route?: string
  error?: string
  duration_ms: number
}

export type InstallState = {
  running?: boolean
  finished?: boolean
  success?: boolean
  error?: string
  log?: string
  started_at?: string
}

export type EnrollState = {
  running?: boolean
  finished?: boolean
  success?: boolean
  error?: string
  log?: string
  login_url?: string
  started_at?: string
}

export type CfZeroTrustStatus = {
  module_enabled: boolean
  installed: boolean
  warp_cli?: string
  daemon_active: boolean
  tun_available: boolean
  mdm_present: boolean
  organization?: string
  registered: boolean
  connected: boolean
  registration?: string
  client_status?: string
  package?: string
  install: InstallState
  enroll: EnrollState
  targets: ProbeTarget[]
  include_subnets: IncludeSubnet[]
  routes: string[]
  notes?: Record<string, string>
}

export type CfZeroTrustStatusResponse = {
  data: CfZeroTrustStatus
  message?: string
  error?: boolean
}

export async function getCfZeroTrustStatus() {
  return ApiService.fetchData<CfZeroTrustStatusResponse>({
    url: `${CFZT_BASE}/status`,
    method: "get",
  })
}

export async function startCfZeroTrustInstall() {
  return ApiService.fetchData<{
    data: { started: boolean; install: InstallState; status: CfZeroTrustStatus }
    message?: string
  }>({
    url: `${CFZT_BASE}/install`,
    method: "post",
  })
}

export async function saveCfZeroTrustOrganization(organization: string) {
  return ApiService.fetchData<CfZeroTrustStatusResponse>({
    url: `${CFZT_BASE}/organization`,
    method: "put",
    data: { organization },
  })
}

export async function startCfZeroTrustEnroll() {
  return ApiService.fetchData<{
    data: {
      started: boolean
      login_url?: string
      enroll: EnrollState
      status: CfZeroTrustStatus
    }
    message?: string
  }>({
    url: `${CFZT_BASE}/enroll`,
    method: "post",
  })
}

export async function applyCfZeroTrustToken(token: string) {
  return ApiService.fetchData<CfZeroTrustStatusResponse>({
    url: `${CFZT_BASE}/enroll/token`,
    method: "post",
    data: { token },
  })
}

export async function enrollCfZeroTrustServiceToken(input: {
  client_id: string
  client_secret: string
}) {
  return ApiService.fetchData<CfZeroTrustStatusResponse>({
    url: `${CFZT_BASE}/enroll/service-token`,
    method: "post",
    data: input,
  })
}

export async function connectCfZeroTrust() {
  return ApiService.fetchData<CfZeroTrustStatusResponse>({
    url: `${CFZT_BASE}/connect`,
    method: "post",
  })
}

export async function disconnectCfZeroTrust() {
  return ApiService.fetchData<CfZeroTrustStatusResponse>({
    url: `${CFZT_BASE}/disconnect`,
    method: "post",
  })
}

export async function saveCfZeroTrustTargets(targets: ProbeTarget[]) {
  return ApiService.fetchData<CfZeroTrustStatusResponse>({
    url: `${CFZT_BASE}/targets`,
    method: "put",
    data: { targets },
  })
}

export async function probeCfZeroTrustTargets() {
  return ApiService.fetchData<{
    data: { results: ProbeResult[]; status: CfZeroTrustStatus }
    message?: string
  }>({
    url: `${CFZT_BASE}/probe`,
    method: "post",
  })
}
