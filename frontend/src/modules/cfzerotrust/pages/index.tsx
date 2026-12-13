import { useMemo, useState } from "react"
import { Link } from "react-router"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import {
  ExternalLink,
  Loader2,
  LogIn,
  Plug,
  Plus,
  RefreshCw,
  Shield,
  Trash2,
  Unplug,
} from "lucide-react"
import { toast } from "sonner"

import ContentLoader from "@/components/content-loader"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Separator } from "@/components/ui/separator"
import { getRequestErrorMessage, withError } from "@/lib/network"

import {
  applyCfZeroTrustToken,
  CFZT_STATUS_KEY,
  connectCfZeroTrust,
  disconnectCfZeroTrust,
  enrollCfZeroTrustServiceToken,
  getCfZeroTrustStatus,
  probeCfZeroTrustTargets,
  saveCfZeroTrustOrganization,
  saveCfZeroTrustTargets,
  startCfZeroTrustEnroll,
  startCfZeroTrustInstall,
  type IncludeSubnet,
  type ProbeResult,
  type ProbeTarget,
} from "./api"

export default function CfZeroTrustPage() {
  const queryClient = useQueryClient()
  const [organization, setOrganization] = useState("")
  const [token, setToken] = useState("")
  const [clientId, setClientId] = useState("")
  const [clientSecret, setClientSecret] = useState("")
  const [draftHost, setDraftHost] = useState("")
  const [draftPort, setDraftPort] = useState("443")
  const [draftName, setDraftName] = useState("")
  const [probes, setProbes] = useState<ProbeResult[]>([])

  const query = useQuery({
    queryKey: [CFZT_STATUS_KEY],
    queryFn: getCfZeroTrustStatus,
    refetchInterval: (q) => {
      const d = q.state.data?.data
      if (d?.install?.running || d?.enroll?.running) return 1500
      return 5000
    },
  })

  const status = query.data?.data
  const [prevOrg, setPrevOrg] = useState(status?.organization)
  if (status?.organization !== prevOrg) {
    setPrevOrg(status?.organization)
    if (status?.organization) setOrganization(status.organization)
  }

  const invalidate = () =>
    queryClient.invalidateQueries({ queryKey: [CFZT_STATUS_KEY] })

  const installMutation = useMutation({
    mutationFn: startCfZeroTrustInstall,
    onSuccess: (res) => {
      toast.success(res.message || "Install started")
      void invalidate()
    },
    onError: (err) =>
      toast.error(getRequestErrorMessage(err, "Failed to start install")),
  })

  const orgMutation = useMutation({
    mutationFn: () => saveCfZeroTrustOrganization(organization.trim()),
    onSuccess: (res) => {
      toast.success(res.message || "Organization saved")
      void invalidate()
    },
    onError: (err) =>
      toast.error(getRequestErrorMessage(err, "Failed to save organization")),
  })

  const enrollMutation = useMutation({
    mutationFn: startCfZeroTrustEnroll,
    onSuccess: (res) => {
      toast.success(res.message || "Enrollment started")
      const url = res.data?.login_url || res.data?.enroll?.login_url
      if (url) window.open(url, "_blank", "noopener,noreferrer")
      void invalidate()
    },
    onError: (err) =>
      toast.error(getRequestErrorMessage(err, "Failed to start Cloudflare login")),
  })

  const tokenMutation = useMutation({
    mutationFn: () => applyCfZeroTrustToken(token.trim()),
    onSuccess: (res) => {
      toast.success(res.message || "Token applied")
      setToken("")
      void invalidate()
    },
    onError: (err) =>
      toast.error(getRequestErrorMessage(err, "Failed to apply token")),
  })

  const serviceMutation = useMutation({
    mutationFn: () =>
      enrollCfZeroTrustServiceToken({
        client_id: clientId.trim(),
        client_secret: clientSecret.trim(),
      }),
    onSuccess: (res) => {
      toast.success(res.message || "Service token enrollment finished")
      setClientSecret("")
      void invalidate()
    },
    onError: (err) =>
      toast.error(getRequestErrorMessage(err, "Service token enrollment failed")),
  })

  const connectMutation = useMutation({
    mutationFn: connectCfZeroTrust,
    onSuccess: (res) => {
      toast.success(res.message || "Connected")
      void invalidate()
    },
    onError: (err) =>
      toast.error(getRequestErrorMessage(err, "Connect failed")),
  })

  const disconnectMutation = useMutation({
    mutationFn: disconnectCfZeroTrust,
    onSuccess: (res) => {
      toast.success(res.message || "Disconnected")
      void invalidate()
    },
    onError: (err) =>
      toast.error(getRequestErrorMessage(err, "Disconnect failed")),
  })

  const targetsMutation = useMutation({
    mutationFn: saveCfZeroTrustTargets,
    onSuccess: (res) => {
      toast.success(res.message || "Targets saved")
      void invalidate()
    },
    onError: (err) =>
      toast.error(getRequestErrorMessage(err, "Failed to save targets")),
  })

  const probeMutation = useMutation({
    mutationFn: probeCfZeroTrustTargets,
    onSuccess: (res) => {
      setProbes(res.data?.results || [])
      toast.success(res.message || "Probes finished")
      void invalidate()
    },
    onError: (err) =>
      toast.error(getRequestErrorMessage(err, "Probe failed")),
  })

  const loginURL = status?.enroll?.login_url || ""
  const targets = status?.targets || []
  const includeSubnets = status?.include_subnets || []
  const installing = Boolean(status?.install?.running || installMutation.isPending)

  const refreshIncludes = () => {
    void query.refetch()
  }

  const statusBadge = useMemo(() => {
    if (!status?.installed) return <Badge variant="outline">Not installed</Badge>
    if (status.connected) return <Badge>Connected</Badge>
    if (status.registered) return <Badge variant="secondary">Registered</Badge>
    return <Badge variant="secondary">Installed</Badge>
  }, [status])

  const addTarget = () => {
    const host = draftHost.trim()
    if (!host) return
    const port = Number(draftPort || "443")
    const next: ProbeTarget[] = [
      ...targets,
      { name: draftName.trim(), host, port: Number.isFinite(port) ? port : 443 },
    ]
    targetsMutation.mutate(next)
    setDraftHost("")
    setDraftName("")
    setDraftPort("443")
  }

  return (
    <ContentLoader
      title="Zero Trust"
      description="Install the Cloudflare One Client, sign in with Cloudflare, and reach private subnets allowed by your Zero Trust organization."
      breadcrumb={[{ label: "Zero Trust" }]}
      isLoading={query.isLoading}
      error={withError(query.error, query.data)}
      showHeaderSeparator
    >
      <div className="space-y-8">
        <section className="space-y-4">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div className="space-y-1">
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-sm font-medium">Cloudflare One Client</h2>
                {statusBadge}
              </div>
              <p className="text-sm text-muted-foreground">
                Linux installs use the official Cloudflare package repo
                (`cloudflare-mesh` or `cloudflare-warp`) and `warp-cli`.
              </p>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => void query.refetch()}
              >
                <RefreshCw className="size-3.5" />
                Refresh
              </Button>
              <Button
                type="button"
                size="sm"
                disabled={Boolean(status?.installed) || installing}
                onClick={() => installMutation.mutate()}
              >
                {installing ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Shield className="size-3.5" />
                )}
                {installing ? "Installing…" : "Install client"}
              </Button>
            </div>
          </div>
          <Separator />
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <Fact label="Package" value={status?.package || "—"} />
            <Fact label="Daemon" value={status?.daemon_active ? "warp-svc active" : "stopped"} />
            <Fact label="TUN device" value={status?.tun_available ? "/dev/net/tun ready" : "missing"} />
            <Fact label="Organization" value={status?.organization || "not set"} />
          </div>
          {!status?.tun_available ? (
            <p className="text-sm text-muted-foreground">
              {status?.notes?.tun}
            </p>
          ) : null}
          {status?.install?.error ? (
            <p className="text-sm text-destructive">{status.install.error}</p>
          ) : null}
          {status?.install?.log ? (
            <pre className="max-h-56 overflow-auto rounded-xl border bg-card p-3 font-mono text-xs whitespace-pre-wrap">
              {status.install.log}
            </pre>
          ) : null}
        </section>

        <section className="space-y-4">
          <div>
            <h2 className="text-sm font-medium">Sign in with Cloudflare</h2>
            <p className="mt-1 text-sm text-muted-foreground">
              Enter the Zero Trust team name, then complete Cloudflare Access
              login in the browser. Identity enrollment is what produces user
              logs in Zero Trust. {status?.notes?.login}
            </p>
          </div>
          <Separator />
          <div className="grid gap-4 md:grid-cols-[1fr_auto]">
            <div className="space-y-2">
              <Label htmlFor="zt-org">Team name</Label>
              <Input
                id="zt-org"
                value={organization}
                placeholder="your-team-name"
                onChange={(e) => setOrganization(e.target.value)}
              />
            </div>
            <div className="flex items-end gap-2">
              <Button
                type="button"
                variant="outline"
                disabled={!organization.trim() || orgMutation.isPending}
                onClick={() => orgMutation.mutate()}
              >
                Save team
              </Button>
              <Button
                type="button"
                disabled={
                  !status?.installed ||
                  !organization.trim() ||
                  enrollMutation.isPending ||
                  Boolean(status?.enroll?.running)
                }
                onClick={() => enrollMutation.mutate()}
              >
                {enrollMutation.isPending || status?.enroll?.running ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <LogIn className="size-3.5" />
                )}
                Login with Cloudflare
              </Button>
            </div>
          </div>
          {loginURL ? (
            <div className="rounded-xl border bg-card p-4">
              <p className="text-sm font-medium">Cloudflare login URL</p>
              <a
                href={loginURL}
                target="_blank"
                rel="noreferrer"
                className="mt-1 inline-flex items-center gap-1 break-all text-sm underline underline-offset-2"
              >
                {loginURL}
                <ExternalLink className="size-3.5" />
              </a>
            </div>
          ) : null}
          <div className="grid gap-3 md:grid-cols-[1fr_auto]">
            <div className="space-y-2">
              <Label htmlFor="zt-token">Registration token or URL</Label>
              <Input
                id="zt-token"
                value={token}
                placeholder="com.cloudflare.warp://team.cloudflareaccess.com/auth?token=…"
                onChange={(e) => setToken(e.target.value)}
              />
            </div>
            <div className="flex items-end">
              <Button
                type="button"
                variant="outline"
                disabled={!token.trim() || tokenMutation.isPending}
                onClick={() => tokenMutation.mutate()}
              >
                Apply token
              </Button>
            </div>
          </div>
          <div className="rounded-xl border bg-card p-4 space-y-3">
            <p className="text-sm font-medium">Headless service token</p>
            <p className="text-sm text-muted-foreground">
              Use this only when the host cannot open a browser. Service-token
              devices enroll without a user identity, so identity-based logs are
              unavailable.
            </p>
            <div className="grid gap-3 md:grid-cols-2">
              <Input
                value={clientId}
                placeholder="Client ID"
                onChange={(e) => setClientId(e.target.value)}
              />
              <Input
                type="password"
                value={clientSecret}
                placeholder="Client secret"
                onChange={(e) => setClientSecret(e.target.value)}
              />
            </div>
            <Button
              type="button"
              variant="outline"
              disabled={
                !status?.installed ||
                !clientId.trim() ||
                !clientSecret.trim() ||
                serviceMutation.isPending
              }
              onClick={() => serviceMutation.mutate()}
            >
              Enroll with service token
            </Button>
          </div>
          {status?.registration ? (
            <pre className="max-h-40 overflow-auto rounded-xl border bg-muted/40 p-3 font-mono text-xs whitespace-pre-wrap">
              {status.registration}
            </pre>
          ) : null}
        </section>

        <section className="space-y-4">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h2 className="text-sm font-medium">Connect and reach allowed subnets</h2>
              <p className="mt-1 text-sm text-muted-foreground">
                After login, connect the client. Private CIDRs become reachable
                only when Zero Trust has a tunnel/mesh route for that range and
                the device profile Split Tunnels send it through WARP.{" "}
                {status?.notes?.subnets} The local LAN address stays reachable
                while connected.
              </p>
            </div>
            <div className="flex gap-2">
              <Button
                type="button"
                size="sm"
                disabled={!status?.registered || connectMutation.isPending}
                onClick={() => connectMutation.mutate()}
              >
                <Plug className="size-3.5" />
                Connect
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={!status?.installed || disconnectMutation.isPending}
                onClick={() => disconnectMutation.mutate()}
              >
                <Unplug className="size-3.5" />
                Disconnect
              </Button>
            </div>
          </div>
          <Separator />
          {status?.client_status ? (
            <pre className="max-h-32 overflow-auto rounded-xl border bg-muted/40 p-3 font-mono text-xs whitespace-pre-wrap">
              {status.client_status}
            </pre>
          ) : null}
          <div className="space-y-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <p className="text-sm font-medium">Included subnets</p>
                <p className="text-xs text-muted-foreground">
                  CIDRs from the Cloudflare Zero Trust split-tunnel include
                  list.
                </p>
              </div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={query.isRefetching}
                onClick={refreshIncludes}
              >
                {query.isRefetching ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <RefreshCw className="size-3.5" />
                )}
                Refresh
              </Button>
            </div>
            {includeSubnets.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                No included subnets reported by the Cloudflare client.
              </p>
            ) : (
              <div className="space-y-2">
                {includeSubnets.map((subnet: IncludeSubnet) => (
                  <div
                    key={subnet.address}
                    className="flex flex-wrap items-center justify-between gap-2 rounded-xl border bg-card px-3 py-2"
                  >
                    <div>
                      <p className="text-sm font-medium">
                        {subnet.description || subnet.address}
                      </p>
                      {subnet.description ? (
                        <p className="text-xs text-muted-foreground font-mono">
                          {subnet.address}
                        </p>
                      ) : null}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
          {status?.routes?.length ? (
            <div className="space-y-2">
              <p className="text-sm font-medium">WARP routes</p>
              <pre className="max-h-40 overflow-auto rounded-xl border bg-card p-3 font-mono text-xs whitespace-pre-wrap">
                {status.routes.join("\n")}
              </pre>
            </div>
          ) : null}

          <div className="grid gap-3 md:grid-cols-[1fr_1fr_8rem_auto]">
            <Input
              value={draftName}
              placeholder="Name"
              onChange={(e) => setDraftName(e.target.value)}
            />
            <Input
              value={draftHost}
              placeholder="10.0.0.0/24 or host"
              onChange={(e) => setDraftHost(e.target.value)}
            />
            <Input
              value={draftPort}
              placeholder="443"
              onChange={(e) => setDraftPort(e.target.value)}
            />
            <Button type="button" onClick={addTarget} disabled={!draftHost.trim()}>
              <Plus className="size-3.5" />
              Add
            </Button>
          </div>
          <div className="space-y-2">
            {targets.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                Add the private CIDRs or hosts your Zero Trust policy allows.
              </p>
            ) : (
              targets.map((t) => (
                <div
                  key={`${t.host}:${t.port || 443}`}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-xl border bg-card px-3 py-2"
                >
                  <div>
                    <p className="text-sm font-medium">
                      {t.name || t.host}
                    </p>
                    <p className="text-xs text-muted-foreground">
                      {t.host}:{t.port || 443}
                    </p>
                  </div>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    onClick={() =>
                      targetsMutation.mutate(
                        targets.filter(
                          (row) =>
                            !(row.host === t.host && (row.port || 443) === (t.port || 443))
                        )
                      )
                    }
                  >
                    <Trash2 className="size-3.5" />
                  </Button>
                </div>
              ))
            )}
          </div>
          <Button
            type="button"
            variant="outline"
            disabled={targets.length === 0 || probeMutation.isPending}
            onClick={() => probeMutation.mutate()}
          >
            {probeMutation.isPending ? (
              <Loader2 className="size-3.5 animate-spin" />
            ) : null}
            Probe subnets
          </Button>
          {probes.length ? (
            <div className="space-y-2">
              {probes.map((p) => (
                <div
                  key={`${p.target.host}:${p.target.port || 443}`}
                  className="rounded-xl border bg-card p-3"
                >
                  <div className="flex flex-wrap items-center gap-2">
                    <p className="text-sm font-medium">
                      {p.target.name || p.target.host}
                    </p>
                    <Badge variant={p.reachable ? "default" : "destructive"}>
                      {p.reachable ? "Reachable" : "Unreachable"}
                    </Badge>
                    {p.via_warp ? <Badge variant="secondary">via WARP</Badge> : null}
                  </div>
                  <p className="mt-1 text-xs text-muted-foreground">
                    {p.address} · {p.duration_ms}ms
                    {p.route ? ` · ${p.route}` : ""}
                    {p.error ? ` · ${p.error}` : ""}
                  </p>
                </div>
              ))}
            </div>
          ) : null}
        </section>

        <p className="text-xs text-muted-foreground">
          Need the sidebar entry? Enable Zero Trust in{" "}
          <Link to="/settings" className="underline underline-offset-2">
            Settings → General
          </Link>
          .
        </p>
      </div>
    </ContentLoader>
  )
}

function Fact({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-xl border bg-card p-3">
      <p className="text-xs text-muted-foreground">{label}</p>
      <p className="mt-1 text-sm font-medium break-all">{value}</p>
    </div>
  )
}
