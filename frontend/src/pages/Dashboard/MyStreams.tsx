import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { fetchMyStreams, myStreamsQueryKey, submitStream, withdrawStream } from '../../api/streams'
import { streamPlatformNames, type ManagedStream, type StreamPlatform } from '../../types/streams'
import styles from './Dashboard.module.css'

const channelLabels: Record<StreamPlatform, string> = {
  twitch: 'Twitch login',
  youtube: 'YouTube @handle or channel ID',
}

function statusMessage(stream: ManagedStream): string {
  switch (stream.status) {
    case 'pending':
      return 'Waiting for an officer to review it.'
    case 'approved':
      return 'Approved. It shows on the Streams page.'
    case 'declined':
      return stream.declineReason ? `Declined: ${stream.declineReason}` : 'Declined.'
  }
}

function useRefreshStreams() {
  const queryClient = useQueryClient()
  return () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: myStreamsQueryKey }),
      queryClient.invalidateQueries({ queryKey: ['streams'] }),
    ])
}

function MyStream({ stream }: { stream: ManagedStream }) {
  const refresh = useRefreshStreams()
  const withdraw = useMutation({ mutationFn: () => withdrawStream(stream.id), onSuccess: refresh })

  return (
    <li className={styles.rankRequest} aria-label={`${streamPlatformNames[stream.platform]} channel ${stream.streamerName}`}>
      <p>
        <strong>{stream.streamerName}</strong> on {streamPlatformNames[stream.platform]} ({stream.handle ?? stream.channel})
      </p>
      <p className={styles.hint}>{statusMessage(stream)}</p>
      {stream.canVerify && (
        <p>
          <a href={`/api/me/streams/${stream.id}/twitch-verify`} className={styles.linkButton}>
            Verify with Twitch
          </a>
          <span className={styles.hint}> Sign in on Twitch to prove the channel is yours and skip the review.</span>
        </p>
      )}
      {stream.status !== 'approved' && (
        <button type="button" className={styles.button} disabled={withdraw.isPending} onClick={() => withdraw.mutate()}>
          {stream.status === 'pending' ? 'Withdraw' : 'Remove'}
        </button>
      )}
      {withdraw.isError && (
        <p role="alert" className={styles.error}>
          {withdraw.error.message}
        </p>
      )}
    </li>
  )
}

function SubmitForm() {
  const refresh = useRefreshStreams()
  const [platform, setPlatform] = useState<StreamPlatform>('twitch')
  const [channel, setChannel] = useState('')
  const [streamerName, setStreamerName] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const submit = useMutation({
    mutationFn: () => submitStream({ platform, channel, streamerName }),
    onSuccess: async () => {
      setChannel('')
      setStreamerName('')
      setSubmitted(true)
      await refresh()
    },
  })

  function send(event: FormEvent) {
    event.preventDefault()
    setSubmitted(false)
    submit.mutate()
  }

  return (
    <form className={styles.requestForm} aria-label="Submit a channel" onSubmit={send}>
      <label className={styles.specField}>
        <span>Platform</span>
        <select className={styles.select} value={platform} onChange={(event) => setPlatform(event.target.value as StreamPlatform)}>
          <option value="twitch">{streamPlatformNames.twitch}</option>
          <option value="youtube">{streamPlatformNames.youtube}</option>
        </select>
      </label>
      <label className={styles.specField}>
        <span>{channelLabels[platform]}</span>
        <input className={styles.textarea} value={channel} onChange={(event) => setChannel(event.target.value)} required />
      </label>
      <label className={styles.specField}>
        <span>Display name</span>
        <input
          className={styles.textarea}
          value={streamerName}
          onChange={(event) => setStreamerName(event.target.value)}
          required
          maxLength={100}
        />
      </label>
      <div className={styles.formActions}>
        <button type="submit" className={styles.button} disabled={submit.isPending}>
          Submit channel
        </button>
      </div>
      {submitted && (
        <p role="status" className={`${styles.hint} ${styles.formMessage}`}>
          Submitted. An officer will review it before it shows on the site.
        </p>
      )}
      {submit.isError && (
        <p role="alert" className={`${styles.error} ${styles.formMessage}`}>
          {submit.error.message}
        </p>
      )}
    </form>
  )
}

const verificationMessages: Record<string, string> = {
  verified: 'Your Twitch account matches the channel, so it is approved and shows on the Streams page.',
  mismatch: 'The Twitch account you signed in with does not own that channel. It is still waiting for an officer to review it.',
  'not-pending': 'That channel is no longer waiting for review, so it was not changed.',
  blocked: 'You cannot submit channels, so the channel was not approved.',
  'channel-blocked': 'That channel cannot be submitted, so it was not approved.',
}

export function MyStreams({ canSubmit, verification }: { canSubmit: boolean; verification: string | null }) {
  const streams = useQuery({ queryKey: myStreamsQueryKey, queryFn: fetchMyStreams })

  return (
    <section aria-labelledby="streams-heading" className={styles.section}>
      <h2 id="streams-heading" className={styles.sectionTitle}>
        My streams
      </h2>
      {verification !== null && verification in verificationMessages && (
        <p role="status" className={styles.hint}>
          {verificationMessages[verification]}
        </p>
      )}
      {streams.isError && <p className={styles.hint}>Your channels could not be loaded.</p>}
      {streams.isSuccess && streams.data.length > 0 && (
        <ul className={styles.characters} aria-label="My channels">
          {streams.data.map((stream) => (
            <MyStream key={stream.id} stream={stream} />
          ))}
        </ul>
      )}
      {canSubmit ? (
        <>
          <p>Add your Twitch or YouTube channel to the Streams page. An officer reviews each one first.</p>
          <SubmitForm />
        </>
      ) : (
        <p className={styles.hint}>Only members of the guild&apos;s Discord server can submit a channel.</p>
      )}
    </section>
  )
}
