/** Raw key-value pair returned by GET /api/option/ */
export interface SystemOption {
  key: string
  value: string
}

/** Effective channel monitor settings returned alongside GET /api/option/ */
export interface ChannelMonitorEffective {
  node_name?: string
  auto_test_channel_enabled: boolean
  auto_test_channel_minutes: number
  channel_recovery_minutes: number
  channel_test_mode: string
  channel_test_concurrency: number
  enabled_by?: string
  interval_by?: string
}
