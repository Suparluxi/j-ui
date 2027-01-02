export interface AgentMemory {
  usedBytes: number;
  totalBytes: number;
  percent: number;
}

export interface RemoteRuntime {
  hostname?: string;
  os?: string;
  arch?: string;
  kernel?: string;
  cpuModel?: string;
  cpuCores?: number;
  virtualization?: string;
  ipv4?: string;
  ipv6?: string;
  agentVersion?: string;
  uptimeSeconds: number;
  cpuPercent: number;
  load?: number[];
  memory: AgentMemory;
  disk: AgentMemory;
  interface?: string;
  rxBytesPerSecond: number;
  txBytesPerSecond: number;
  systemdUnits?: Record<string, string>;
  reportedAt: number;
}

export type RemoteServerState = "online" | "offline" | "waiting";

export interface RemoteServerView {
  id: number;
  name: string;
  role: string;
  countryCode: string;
  host: string;
  provider: string;
  providerUrl: string;
  billingMode: string;
  resetDay: number;
  quotaBytes: number;
  calibrationBytes: number;
  calibrationCycle?: string;
  expiresAt: string;
  notes: string;
  iface: string;
  cycleRx: number;
  cycleTx: number;
  totalRx: number;
  totalTx: number;
  lastSeenAt: number;
  state: RemoteServerState;
  online: boolean;
  runtime?: RemoteRuntime;
  cycleUsedBytes: number;
  daysUntilExpiry?: number;
  resetDaysLeft: number;
  createdAt: string;
  updatedAt: string;
}

export type MonitorKind = "http" | "tcp" | "systemd";
export type MonitorStatus = "up" | "down" | "degraded" | "unknown";

export interface ServiceMonitorView {
  id: number;
  serverId: number;
  serverName: string;
  name: string;
  kind: MonitorKind;
  target: string;
  expectedStatus: number;
  intervalSec: number;
  timeoutSec: number;
  enabled: boolean;
  lastStatus: MonitorStatus;
  lastLatencyMs: number;
  lastHttpCode: number;
  certDaysLeft: number;
  lastError: string;
  lastCheckedAt: number;
  createdAt: string;
  updatedAt: string;
}

export interface FleetLocal {
  name: string;
  host: string;
  hostname: string;
  countryCode: string;
  provider: string;
  providerUrl: string;
  expiresAt: string;
  daysUntilExpiry?: number;
  notes: string;
  os: string;
  kernel: string;
  arch: string;
  cpuModel: string;
  cpuCores: number;
  virtualization: string;
  ipv4: string;
  ipv6: string;
  uptimeSeconds: number;
}

export interface FleetOverview {
  local: FleetLocal;
  servers: RemoteServerView[];
  monitors: ServiceMonitorView[];
  generatedAt: number;
}
