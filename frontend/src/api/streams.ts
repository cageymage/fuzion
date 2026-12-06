import type {
  ManagedStream,
  Stream,
  StreamBlock,
  StreamBlockInput,
  StreamBlockScope,
  StreamChannelInput,
  StreamDecision,
  SuggestedVideo,
} from '../types/streams'
import { apiDelete, apiGet, apiGetOptional, apiSend } from './client'

export const managedStreamsQueryKey = ['streams', 'manage'] as const
export const pendingStreamCountQueryKey = ['streams', 'pending-count'] as const
export const streamBlocksQueryKey = ['streams', 'blocks'] as const
export const myStreamsQueryKey = ['me', 'streams'] as const

export function fetchLiveStreams(): Promise<Stream[]> {
  return apiGet<Stream[]>('/streams/live')
}

export function fetchStreams(): Promise<Stream[]> {
  return apiGet<Stream[]>('/streams')
}

export function fetchSuggestedVideo(): Promise<SuggestedVideo | null> {
  return apiGetOptional<SuggestedVideo>('/streams/suggested-video')
}

export function fetchManagedStreams(): Promise<ManagedStream[]> {
  return apiGet<ManagedStream[]>('/streams/manage')
}

export function createStream(input: StreamChannelInput): Promise<ManagedStream> {
  return apiSend<ManagedStream>('POST', '/streams', input)
}

export function updateStream(id: string, input: Omit<StreamChannelInput, 'platform'>): Promise<ManagedStream> {
  return apiSend<ManagedStream>('PUT', `/streams/${id}`, input)
}

export function deleteStream(id: string): Promise<void> {
  return apiDelete(`/streams/${id}`)
}

export function fetchMyStreams(): Promise<ManagedStream[]> {
  return apiGet<ManagedStream[]>('/me/streams')
}

export function submitStream(input: StreamChannelInput): Promise<ManagedStream> {
  return apiSend<ManagedStream>('POST', '/me/streams', input)
}

export function withdrawStream(id: string): Promise<void> {
  return apiDelete(`/me/streams/${id}`)
}

export function fetchPendingStreamCount(): Promise<{ pending: number }> {
  return apiGet<{ pending: number }>('/streams/pending-count')
}

export function resolveStream(id: string, status: StreamDecision, reason: string): Promise<ManagedStream> {
  return apiSend<ManagedStream>('PATCH', `/streams/${id}`, { status, reason })
}

export function fetchStreamBlocks(): Promise<StreamBlock[]> {
  return apiGet<StreamBlock[]>('/streams/blocks')
}

export function blockStreamChannel(input: StreamBlockInput): Promise<StreamBlock> {
  const { platform, channel, reason } = input
  return apiSend<StreamBlock>('POST', '/streams/blocks', { platform, channel, reason })
}

export function blockFromStream(id: string, scope: StreamBlockScope, reason: string): Promise<StreamBlock> {
  return apiSend<StreamBlock>('POST', `/streams/${id}/block`, { scope, reason })
}

export function unblockStream(id: string): Promise<void> {
  return apiDelete(`/streams/blocks/${id}`)
}
