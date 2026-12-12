import ApiService from "@/lib/network"

export const SETTINGS_GENERAL_FETCH_KEY = "settingsgeneral"
export const SETTINGS_GENERAL_BASE = "/settings/general"

export type DockerModuleStatus = {
  binary_present: boolean
  running: boolean
  installed: boolean
  software_id: string
  software_name: string
}

export type KubernetesModuleStatus = {
  configured: boolean
  active_id: string
  files: number
}

export type ProxymanagerModuleStatus = {
  active_engine: string
  dirty: boolean
  configured: boolean
  last_applied_at?: string
}

export type BrewModuleStatus = {
  binary_present: boolean
  brew_path?: string
  prefix?: string
  installing?: boolean
  bootstrap?: {
    running?: boolean
    finished?: boolean
    success?: boolean
    error?: string
    log?: string
  }
}

export type GeneralSettings = {
  workspace_name: string
  workspace_description: string
  docker_enabled: boolean
  kubernetes_enabled: boolean
  proxymanager_enabled: boolean
  brew_enabled: boolean
  cfzerotrust_enabled: boolean
  localhost_auto_login: boolean
  docker: DockerModuleStatus
  kubernetes: KubernetesModuleStatus
  proxymanager: ProxymanagerModuleStatus
  brew: BrewModuleStatus
  cfzerotrust: {
    installed: boolean
    registered: boolean
    connected: boolean
    installing?: boolean
  }
}

export type GeneralSettingsResponse = {
  data: GeneralSettings
  message?: string
  error?: boolean
}

export async function getGeneralSettings() {
  return ApiService.fetchData<GeneralSettingsResponse>({
    url: SETTINGS_GENERAL_BASE,
    method: "get",
  })
}

export async function updateGeneralSettings(input: {
  workspace_name: string
  workspace_description: string
}) {
  return ApiService.fetchData<GeneralSettingsResponse>({
    url: SETTINGS_GENERAL_BASE,
    method: "put",
    data: {
      workspace_name: input.workspace_name,
      workspace_description: input.workspace_description,
    },
  })
}

export async function updateModuleSettings(input: {
  docker_enabled?: boolean
  kubernetes_enabled?: boolean
  proxymanager_enabled?: boolean
  brew_enabled?: boolean
  cfzerotrust_enabled?: boolean
  localhost_auto_login?: boolean
}) {
  return ApiService.fetchData<GeneralSettingsResponse>({
    url: `${SETTINGS_GENERAL_BASE}/modules`,
    method: "put",
    data: input,
  })
}
