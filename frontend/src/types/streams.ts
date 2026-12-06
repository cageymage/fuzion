export interface SuggestedVideo {
  id: string
  title: string
}

export interface Stream {
  id: string
  streamerName: string
  gameName: string
  title: string
  viewerCount: number
  thumbnailUrl: string | null
  avatarUrl: string | null
  channelUrl: string
  isLive: boolean
  isLiveOtherGame: boolean
  platform: StreamPlatform
}

export type StreamPlatform = 'twitch' | 'youtube'

export const streamPlatformNames: Record<StreamPlatform, string> = {
  twitch: 'Twitch',
  youtube: 'YouTube',
}

export type StreamStatus = 'pending' | 'approved' | 'declined'

export interface ManagedStream {
  id: string
  streamerName: string
  platform: StreamPlatform
  channel: string
  handle: string | null
  channelUrl: string
  status: StreamStatus
  ownerName: string | null
  declineReason: string
  canVerify?: boolean
}

export interface StreamChannelInput {
  platform: StreamPlatform
  channel: string
  streamerName: string
}

export type StreamDecision = 'approved' | 'declined'

export type StreamBlockScope = 'user' | 'channel'

export interface StreamBlock {
  id: string
  kind: StreamBlockScope
  userName: string | null
  platform: StreamPlatform | null
  channel: string | null
  reason: string
  createdAt: string
}

export interface StreamBlockInput {
  platform: StreamPlatform
  channel: string
  reason: string
}
