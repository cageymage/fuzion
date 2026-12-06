import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../../api/client'
import {
  blockFromStream,
  blockStreamChannel,
  createStream,
  deleteStream,
  fetchManagedStreams,
  fetchStreamBlocks,
  managedStreamsQueryKey,
  resolveStream,
  streamBlocksQueryKey,
  unblockStream,
  updateStream,
} from '../../api/streams'
import type { StreamBlockInput, StreamBlockScope, StreamChannelInput, StreamDecision } from '../../types/streams'

function isAccessDenied(error: unknown): boolean {
  return error instanceof ApiError && (error.status === 401 || error.status === 403)
}

export function useManagedStreams() {
  return useQuery({
    queryKey: managedStreamsQueryKey,
    queryFn: fetchManagedStreams,
    // Retrying a 401 or 403 only delays the not-authorized message for someone following the Discord link.
    retry: (failureCount, error) => !isAccessDenied(error) && failureCount < 1,
  })
}

// Every public stream list sits under ['streams'], so one invalidation refreshes the officer list too.
function useRefreshStreams() {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: ['streams'] })
}

export function useCreateStream() {
  const refresh = useRefreshStreams()
  return useMutation({ mutationFn: (input: StreamChannelInput) => createStream(input), onSuccess: refresh })
}

export function useUpdateStream() {
  const refresh = useRefreshStreams()
  return useMutation({
    mutationFn: ({ id, ...input }: { id: string; channel: string; streamerName: string }) => updateStream(id, input),
    onSuccess: refresh,
  })
}

export function useDeleteStream() {
  const refresh = useRefreshStreams()
  return useMutation({ mutationFn: (id: string) => deleteStream(id), onSuccess: refresh })
}

export function useResolveStream() {
  const refresh = useRefreshStreams()
  return useMutation({
    mutationFn: ({ id, status, reason }: { id: string; status: StreamDecision; reason: string }) =>
      resolveStream(id, status, reason),
    onSuccess: refresh,
  })
}

export function useStreamBlocks() {
  return useQuery({ queryKey: [...streamBlocksQueryKey], queryFn: fetchStreamBlocks })
}

export function useBlockChannel() {
  const refresh = useRefreshStreams()
  return useMutation({ mutationFn: (input: StreamBlockInput) => blockStreamChannel(input), onSuccess: refresh })
}

export function useBlockFromStream() {
  const refresh = useRefreshStreams()
  return useMutation({
    mutationFn: ({ id, scope, reason }: { id: string; scope: StreamBlockScope; reason: string }) =>
      blockFromStream(id, scope, reason),
    onSuccess: refresh,
  })
}

export function useUnblock() {
  const refresh = useRefreshStreams()
  return useMutation({ mutationFn: (id: string) => unblockStream(id), onSuccess: refresh })
}
