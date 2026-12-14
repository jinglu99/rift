export type AgentInfo = {
  kind: 'claude-code' | 'agy';
  installed: boolean;
  version?: string;
  logged_in: boolean;
  token_expires_at?: string;
};

export type DeviceInfo = {
  device_id: string;
  name: string;
  owner: string;
  platform: string;
  riftd_version: string;
  protocol: number;
  agents: AgentInfo[] | null;
  workdirs: string[] | null;
};
