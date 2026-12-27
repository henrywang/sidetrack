import { useEffect, useRef, useState } from 'react'
import { api, type Entry, type Status, type Task } from './api'
import { useApp } from './app'
import { capital, dueText, isAgent, moment, REPEAT, STATUS } from './words'

/** The task's story: it leaves the main line, gathers steps, and stops in pink where it needs you. */
function Story({ task, log }: { task: Task; log: Entry[] }) {
  const steps = log.filter(e => e.kind !== 'event' || ['Started work', 'Asked for review', 'Sent this back'].includes(e.text))
  if (!steps.some(e => e.agent)) return null
  const shown = steps.slice(-3)
  const end = task.status === 'done' ? 'Finished' : task.needs === 'question' ? 'Needs your answer' : task.needs ? 'Needs your review' : ''
  const W = 142, n = shown.length + (end ? 1 : 0), x = (i: number) => 71 + W * i, last = x(n), width = W * (n + 2)
  const done = task.status === 'done'
  return <section className="story" aria-label="Progress"><div style={{ width }}>
    <svg aria-hidden="true" width={width} height="62" fill="none">
      <path className="rail" d={`M0 50H${width}`} strokeWidth="5" />
      <path className="rail" d={`M71 50C116 50 116 16 160 16H${last}`} strokeWidth="4" />
      <path className={done ? 'rail' : 'later'} d={`M${last} 16H${last + 36}C${last + 80} 16 ${last + 80} 50 ${last + 122} 50`} strokeWidth={done ? 4 : 3} />
      <circle className="dot" cx="71" cy="50" r="8" />
      {shown.map((e, i) => <circle key={e.id} className={e.agent ? 'dot' : 'dot you'} cx={x(i + 1)} cy="16" r="7" />)}
      {end && <circle className={done ? 'finished' : 'signal'} cx={last} cy="16" r={done ? 9 : 13} />}
    </svg>
    <ol style={{ gridTemplateColumns: `repeat(${n + 2}, ${W}px)` }}>
      <li><b>Created</b><small>{moment(task.created)}</small></li>
      {shown.map(e => <li key={e.id}><b className="clamp">{e.kind === 'question' ? 'Asked: ' : ''}{e.text}</b><small>{capital(e.author)}, {moment(e.created)}</small></li>)}
      {end && <li><b className={done ? '' : 'need'}>{end}</b><small>{done ? moment(task.done) : 'since ' + moment(task.agent_seen || task.updated)}</small></li>}
    </ol>
  </div></section>
}

export function TaskPage({ id }: { id: number }) {
  const { data, act, setStatus, editTask, say } = useApp()
  const [page, setPage] = useState<{ task: Task; activity: Entry[] } | null>(null)
  const [missing, setMissing] = useState('')
  const [draft, setDraft] = useState('')
  const [edit, setEdit] = useState<{ id: number; text: string } | null>(null)
  const box = useRef<HTMLTextAreaElement>(null)

  useEffect(() => {
    let old = false
    api<{ task: Task; activity: Entry[] }>('GET', `tasks/${id}`).then(p => { if (!old) { setPage(p); setMissing('') } }, e => { if (!old) setMissing(e.message) })
    return () => { old = true }
  }, [id, data.rev])

  if (missing) return <><h1>Not found</h1><p>{missing} <a className="link" href="#/board">Back to the board</a></p></>
  if (!page) return null
  const { task: t, activity } = page
  const project = data.projects.find(p => p.id === t.project_id)
  const sprint = data.sprints.find(s => s.id === t.sprint_id)

  const post = async (then?: Status) => {
    const text = draft.trim()
    if (text) {
      if (!await act(() => api('POST', `tasks/${id}/comments`, { text }))) return
      setDraft('')
    }
    if (then) await setStatus(t, then)
  }
  const sendBack = async () => {
    const said = draft.trim() !== ''
    await post('doing')
    if (!said) { say({ text: 'Sent back. Add a comment to say what to change.' }); box.current?.focus() }
  }
  const remove = async (e: Entry) => {
    if (await act(() => api('DELETE', `comments/${e.id}`))) say({ text: 'Comment deleted.' })
  }

  return <div className="narrow">
    <header className="top">
      <div>
        <p className="soft">{project?.name}, {t.kind} {t.id}</p>
        <h1>{t.title}</h1>
        <p className="meta big">
          {t.kind === 'issue' && <span className="tag">Issue</span>}<span>{STATUS[t.status]}</span>
          {t.priority && <span className={t.priority}>{capital(t.priority)} priority</span>}
          {t.due && t.status !== 'done' && <span className={t.due < data.today ? 'late' : ''}>Due {dueText(t.due, data.today)}</span>}
          {t.repeat && <span>{capital(REPEAT[t.repeat])}</span>}
          {sprint && <a href={`#/board?sprint=${sprint.id}`}>{sprint.name}</a>}
          {t.labels.map(l => <span key={l} className="chip">{data.labels.find(x => x.id === l)?.name}</span>)}
          {t.assignee && <span>{t.assignee === 'you' ? 'Yours' : `With ${t.assignee}`}</span>}
          <button className="link" onClick={() => editTask(t)}>Edit details</button>
        </p>
      </div>
      <div className="acts">
        {t.status === 'todo' && !isAgent(t.assignee) && <button onClick={() => setStatus(t, 'doing')}>Start</button>}
        {t.status === 'review' && <button onClick={sendBack}>{isAgent(t.assignee) ? `Send back to ${t.assignee}` : 'Send back'}</button>}
        {t.status === 'done' ? <button onClick={() => setStatus(t, 'todo')}>Reopen</button> : <button className="main" onClick={() => setStatus(t, 'done')}>Mark as done</button>}
      </div>
    </header>
    <Story task={t} log={activity} />
    {t.blocked_by.length > 0 && <p>Waits for {t.blocked_by.map((b, i) => <span key={b}>{i > 0 && ', '}<a className="link" href={`#/task/${b}`}>{data.tasks.find(x => x.id === b)?.title ?? `task ${b}`}</a></span>)}</p>}
    {t.details && <p className="details">{t.details}</p>}

    <h2>Activity</h2>
    <ul className="log">{activity.map(e => <li key={e.id} className={e.agent ? 'agent' : ''}>
      <div><b>{capital(e.author)}</b> <small className="soft">{e.agent && 'agent, '}{moment(e.created)}{e.edited && ', edited'}</small></div>
      {edit?.id === e.id ? <form onSubmit={async x => { x.preventDefault(); if (await act(() => api('PATCH', `comments/${e.id}`, { text: edit.text }))) setEdit(null) }}>
        <textarea autoFocus aria-label="Edit comment" rows={3} value={edit.text} onChange={x => setEdit({ id: e.id, text: x.target.value })} />
        <div className="acts"><button className="main">Save</button><button type="button" onClick={() => setEdit(null)}>Cancel</button></div>
      </form> : e.kind === 'question' ? <div className={e.answered || t.status === 'done' ? 'question' : 'question open'}><b>{e.answered ? 'You answered' : 'Question for you'}</b><div className="text">{e.text}</div></div>
        : <div className={e.kind === 'event' ? 'text soft' : 'text'}>{e.text}</div>}
      {e.author === 'you' && e.kind === 'comment' && edit?.id !== e.id && <div><button className="link" onClick={() => setEdit({ id: e.id, text: e.text })}>Edit</button><button className="link" onClick={() => remove(e)}>Delete</button></div>}
    </li>)}</ul>

    <form className="comment" onSubmit={e => { e.preventDefault(); post() }}>
      <Label />
      <textarea id="comment" ref={box} rows={3} value={draft} onChange={e => setDraft(e.target.value)} placeholder={t.question ? 'Answer the question' : 'Write a note for yourself or your agents'}
        onKeyDown={e => { if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) { e.preventDefault(); post() } }} />
      <div className="acts"><button className="main" disabled={!draft.trim()}>Comment</button>{isAgent(t.assignee) && <small className="soft">{t.assignee} sees comments when it reads this task.</small>}</div>
    </form>
  </div>
}

const Label = () => <label htmlFor="comment">Add a comment</label>
