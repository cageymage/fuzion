import { useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { ApiError } from '../../api/client'
import { useLoginUrl } from '../../hooks/useLoginUrl'
import {
  streamPlatformNames,
  type ManagedStream,
  type StreamBlock,
  type StreamBlockScope,
  type StreamDecision,
  type StreamPlatform,
} from '../../types/streams'
import styles from './OfficerStreams.module.css'
import {
  useBlockChannel,
  useBlockFromStream,
  useCreateStream,
  useDeleteStream,
  useManagedStreams,
  useResolveStream,
  useStreamBlocks,
  useUnblock,
  useUpdateStream,
} from './useOfficerStreams'

const channelLabels: Record<StreamPlatform, string> = {
  twitch: 'Twitch login',
  youtube: 'YouTube @handle or channel ID',
}

const channelHints: Record<StreamPlatform, string> = {
  twitch: 'The name in the channel URL, for example thundermane.',
  youtube: 'For example @thundermane, or an ID starting with UC.',
}

function AddChannelForm({ onAdded }: { onAdded: (name: string) => void }) {
  const create = useCreateStream()
  const [platform, setPlatform] = useState<StreamPlatform>('twitch')
  const [channel, setChannel] = useState('')
  const [streamerName, setStreamerName] = useState('')

  function submit(event: FormEvent) {
    event.preventDefault()
    create.mutate(
      { platform, channel, streamerName },
      {
        onSuccess: () => {
          onAdded(streamerName.trim())
          setChannel('')
          setStreamerName('')
        },
      },
    )
  }

  return (
    <form className={`card ${styles.addForm}`} aria-label="Add a channel" onSubmit={submit}>
      <label className={styles.field}>
        <span>Platform</span>
        <select value={platform} onChange={(event) => setPlatform(event.target.value as StreamPlatform)}>
          <option value="twitch">{streamPlatformNames.twitch}</option>
          <option value="youtube">{streamPlatformNames.youtube}</option>
        </select>
      </label>
      <label className={styles.field}>
        <span>{channelLabels[platform]}</span>
        <input value={channel} onChange={(event) => setChannel(event.target.value)} required />
        <span className={styles.hint}>{channelHints[platform]}</span>
      </label>
      <label className={styles.field}>
        <span>Display name</span>
        <input value={streamerName} onChange={(event) => setStreamerName(event.target.value)} required maxLength={100} />
      </label>
      <div className={styles.actions}>
        <button type="submit" className={styles.button} disabled={create.isPending}>
          Add channel
        </button>
      </div>
      {create.isError && (
        <p role="alert" className={styles.error}>
          {create.error.message}
        </p>
      )}
    </form>
  )
}

function EditForm({ stream, onDone }: { stream: ManagedStream; onDone: (name: string | null) => void }) {
  const update = useUpdateStream()
  const [channel, setChannel] = useState(stream.handle ?? stream.channel)
  const [streamerName, setStreamerName] = useState(stream.streamerName)

  function submit(event: FormEvent) {
    event.preventDefault()
    update.mutate({ id: stream.id, channel, streamerName }, { onSuccess: () => onDone(streamerName.trim()) })
  }

  return (
    <form className={styles.editForm} onSubmit={submit}>
      <label className={styles.field}>
        <span>Display name</span>
        <input value={streamerName} onChange={(event) => setStreamerName(event.target.value)} required maxLength={100} />
      </label>
      <label className={styles.field}>
        <span>{channelLabels[stream.platform]}</span>
        <input value={channel} onChange={(event) => setChannel(event.target.value)} required />
      </label>
      <div className={styles.actions}>
        <button type="submit" className={styles.button} disabled={update.isPending}>
          Save
        </button>
        <button type="button" className={styles.button} onClick={() => onDone(null)}>
          Cancel edit
        </button>
      </div>
      {update.isError && (
        <p role="alert" className={styles.error}>
          {update.error.message}
        </p>
      )}
    </form>
  )
}

interface ChannelRowProps {
  stream: ManagedStream
  onChanged: (message: string) => void
}

function ChannelRow({ stream, onChanged }: ChannelRowProps) {
  const remove = useDeleteStream()
  const [editing, setEditing] = useState(false)
  const [confirming, setConfirming] = useState(false)

  return (
    <li className={`card ${styles.row}`} aria-label={stream.streamerName}>
      {editing ? (
        <EditForm
          stream={stream}
          onDone={(name) => {
            setEditing(false)
            if (name !== null) {
              onChanged(`Saved ${name}.`)
            }
          }}
        />
      ) : (
        <>
          <dl className={styles.detailList}>
            <dt>Name</dt>
            <dd>{stream.streamerName}</dd>
            <dt>Platform</dt>
            <dd>{streamPlatformNames[stream.platform]}</dd>
            <dt>Channel</dt>
            <dd>
              <a href={stream.channelUrl} target="_blank" rel="noreferrer">
                {stream.handle ?? stream.channel}
              </a>
            </dd>
            <dt>Status</dt>
            <dd className={styles.status}>{stream.status}</dd>
            {stream.ownerName && (
              <>
                <dt>Submitted by</dt>
                <dd>{stream.ownerName}</dd>
              </>
            )}
            {stream.declineReason && (
              <>
                <dt>Decline reason</dt>
                <dd>{stream.declineReason}</dd>
              </>
            )}
          </dl>
          <div className={styles.actions}>
            <button type="button" className={styles.button} onClick={() => setEditing(true)}>
              Edit
            </button>
            {!confirming && (
              <button type="button" className={`${styles.button} ${styles.dangerButton}`} onClick={() => setConfirming(true)}>
                Remove
              </button>
            )}
            {confirming && (
              <>
                <span className={styles.confirmText}>Remove {stream.streamerName} from the site?</span>
                <button
                  type="button"
                  className={`${styles.button} ${styles.dangerButton}`}
                  disabled={remove.isPending}
                  onClick={() => remove.mutate(stream.id, { onSuccess: () => onChanged(`Removed ${stream.streamerName}.`) })}
                >
                  Confirm remove
                </button>
                <button type="button" className={styles.button} onClick={() => setConfirming(false)}>
                  Cancel remove
                </button>
              </>
            )}
          </div>
          {remove.isError && (
            <p role="alert" className={styles.error}>
              {remove.error.message}
            </p>
          )}
        </>
      )}
    </li>
  )
}

const maxReasonLength = 500

function PendingSubmission({ stream, onResolved }: { stream: ManagedStream; onResolved: (message: string) => void }) {
  const resolve = useResolveStream()
  const block = useBlockFromStream()
  const [reason, setReason] = useState('')

  function decide(event: FormEvent, status: StreamDecision) {
    event.preventDefault()
    resolve.mutate(
      { id: stream.id, status, reason: reason.trim() },
      { onSuccess: () => onResolved(`${status === 'approved' ? 'Approved' : 'Declined'} ${stream.streamerName}.`) },
    )
  }

  function blockFrom(scope: StreamBlockScope) {
    block.mutate(
      { id: stream.id, scope, reason: reason.trim() },
      { onSuccess: () => onResolved(scope === 'user' ? `Blocked ${stream.ownerName}.` : `Blocked ${stream.handle ?? stream.channel}.`) },
    )
  }

  return (
    <li className={`card ${styles.row}`} aria-label={`Submission ${stream.streamerName}`}>
      <dl className={styles.detailList}>
        <dt>Name</dt>
        <dd>{stream.streamerName}</dd>
        <dt>Platform</dt>
        <dd>{streamPlatformNames[stream.platform]}</dd>
        <dt>Channel</dt>
        <dd>
          <a href={stream.channelUrl} target="_blank" rel="noreferrer">
            {stream.handle ?? stream.channel}
          </a>
        </dd>
        <dt>Submitted by</dt>
        <dd>{stream.ownerName}</dd>
      </dl>
      <form className={styles.editForm}>
        <label className={styles.field}>
          <span>Reason (optional)</span>
          <input value={reason} maxLength={maxReasonLength} onChange={(event) => setReason(event.target.value)} />
        </label>
        <div className={styles.actions}>
          <button type="submit" className={styles.button} disabled={resolve.isPending} onClick={(event) => decide(event, 'approved')}>
            Approve
          </button>
          <button
            type="submit"
            className={`${styles.button} ${styles.dangerButton}`}
            disabled={resolve.isPending}
            onClick={(event) => decide(event, 'declined')}
          >
            Decline
          </button>
          <button type="button" className={`${styles.button} ${styles.dangerButton}`} disabled={block.isPending} onClick={() => blockFrom('user')}>
            Block submitter
          </button>
          <button type="button" className={`${styles.button} ${styles.dangerButton}`} disabled={block.isPending} onClick={() => blockFrom('channel')}>
            Block channel
          </button>
        </div>
        {resolve.isError && (
          <p role="alert" className={styles.error}>
            {resolve.error.message}
          </p>
        )}
        {block.isError && (
          <p role="alert" className={styles.error}>
            {block.error.message}
          </p>
        )}
      </form>
    </li>
  )
}

function describeBlock(block: StreamBlock): string {
  if (block.kind === 'user') {
    return `Member ${block.userName ?? 'who has left'}`
  }
  return `${block.platform ? streamPlatformNames[block.platform] : ''} channel ${block.channel ?? ''}`
}

function BlockRow({ block, onUnblocked }: { block: StreamBlock; onUnblocked: (message: string) => void }) {
  const unblock = useUnblock()
  const description = describeBlock(block)

  return (
    <li className={`card ${styles.row}`} aria-label={description}>
      <dl className={styles.detailList}>
        <dt>Blocked</dt>
        <dd>{description}</dd>
        <dt>Reason</dt>
        <dd>{block.reason || 'None'}</dd>
      </dl>
      <div className={styles.actions}>
        <button
          type="button"
          className={styles.button}
          disabled={unblock.isPending}
          onClick={() => unblock.mutate(block.id, { onSuccess: () => onUnblocked(`Unblocked ${description}.`) })}
        >
          Unblock
        </button>
      </div>
      {unblock.isError && (
        <p role="alert" className={styles.error}>
          {unblock.error.message}
        </p>
      )}
    </li>
  )
}

function BlockChannelForm({ onBlocked }: { onBlocked: (message: string) => void }) {
  const block = useBlockChannel()
  const [platform, setPlatform] = useState<StreamPlatform>('twitch')
  const [channel, setChannel] = useState('')
  const [reason, setReason] = useState('')

  function submit(event: FormEvent) {
    event.preventDefault()
    block.mutate(
      { platform, channel, reason: reason.trim() },
      {
        onSuccess: () => {
          onBlocked(`Blocked ${channel.trim()}.`)
          setChannel('')
          setReason('')
        },
      },
    )
  }

  return (
    <form className={`card ${styles.addForm}`} aria-label="Block a channel" onSubmit={submit}>
      <label className={styles.field}>
        <span>Platform</span>
        <select value={platform} onChange={(event) => setPlatform(event.target.value as StreamPlatform)}>
          <option value="twitch">{streamPlatformNames.twitch}</option>
          <option value="youtube">{streamPlatformNames.youtube}</option>
        </select>
      </label>
      <label className={styles.field}>
        <span>{channelLabels[platform]}</span>
        <input value={channel} onChange={(event) => setChannel(event.target.value)} required />
      </label>
      <label className={styles.field}>
        <span>Reason (optional)</span>
        <input value={reason} maxLength={maxReasonLength} onChange={(event) => setReason(event.target.value)} />
      </label>
      <div className={styles.actions}>
        <button type="submit" className={`${styles.button} ${styles.dangerButton}`} disabled={block.isPending}>
          Block channel
        </button>
      </div>
      {block.isError && (
        <p role="alert" className={styles.error}>
          {block.error.message}
        </p>
      )}
    </form>
  )
}

function Blocks({ onChanged }: { onChanged: (message: string) => void }) {
  const blocks = useStreamBlocks()

  return (
    <>
      <h2 className={styles.subtitle}>Blocks</h2>
      <p className={styles.noticeText}>
        Blocked members cannot submit channels, and blocked channels cannot be submitted. Officers can still add a
        blocked channel directly.
      </p>
      {blocks.isError && <p className={styles.noticeText}>Blocks could not be loaded.</p>}
      {blocks.isSuccess &&
        (blocks.data.length === 0 ? (
          <p className={styles.noticeText}>Nothing is blocked.</p>
        ) : (
          <ul className={styles.list} aria-label="Blocks">
            {blocks.data.map((block) => (
              <BlockRow key={block.id} block={block} onUnblocked={onChanged} />
            ))}
          </ul>
        ))}
      <BlockChannelForm onBlocked={onChanged} />
    </>
  )
}

function AccessDenied({ anonymous }: { anonymous: boolean }) {
  const loginUrl = useLoginUrl()
  return (
    <div className={styles.noticeText}>
      <p>Only officers can manage streams.</p>
      {anonymous && (
        // A plain anchor, not a router Link: the server has to answer this one so it can redirect to Discord.
        <a href={loginUrl}>Log in with Discord</a>
      )}
    </div>
  )
}

export function OfficerStreams() {
  const streams = useManagedStreams()
  const [lastChange, setLastChange] = useState<string | null>(null)
  const pending = streams.data?.filter((stream) => stream.status === 'pending') ?? []
  const others = streams.data?.filter((stream) => stream.status !== 'pending') ?? []

  if (streams.error instanceof ApiError && [401, 403].includes(streams.error.status)) {
    return (
      <section className={styles.page}>
        <h1 className={styles.title}>Streams</h1>
        <AccessDenied anonymous={streams.error.status === 401} />
      </section>
    )
  }

  return (
    <section className={styles.page}>
      <h1 className={styles.title}>Streams</h1>
      <Link to="/dashboard" className={styles.backLink}>
        Back to Dashboard
      </Link>
      <p className={styles.noticeText}>
        Channels listed here appear on the Streams page and in the Live Now widget. Twitch logins are checked
        against Twitch when you save them.
      </p>

      {lastChange && (
        <p role="status" className={styles.noticeText}>
          {lastChange}
        </p>
      )}

      {streams.isSuccess && (
        <>
          <h2 className={styles.subtitle}>Pending submissions</h2>
          {pending.length === 0 ? (
            <p className={styles.noticeText}>No submissions are waiting.</p>
          ) : (
            <ul className={styles.list} aria-label="Pending submissions">
              {pending.map((stream) => (
                <PendingSubmission key={stream.id} stream={stream} onResolved={setLastChange} />
              ))}
            </ul>
          )}
        </>
      )}

      <h2 className={styles.subtitle}>Add a channel</h2>
      <AddChannelForm onAdded={(name) => setLastChange(`Added ${name}.`)} />

      <h2 className={styles.subtitle}>Channels</h2>
      {streams.isPending && <p className={styles.noticeText}>Loading channels…</p>}
      {streams.isError && <p className={styles.noticeText}>Channels could not be loaded.</p>}
      {streams.isSuccess &&
        (others.length === 0 ? (
          <p className={styles.noticeText}>No channels yet.</p>
        ) : (
          <ul className={styles.list} aria-label="Channels">
            {others.map((stream) => (
              <ChannelRow key={stream.id} stream={stream} onChanged={setLastChange} />
            ))}
          </ul>
        ))}

      <Blocks onChanged={setLastChange} />
    </section>
  )
}
