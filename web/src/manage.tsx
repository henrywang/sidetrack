import { useState, type FormEvent } from 'react'
import { api, type Label, type Sprint } from './api'
import { useApp } from './app'
import { Dialog, Field } from './forms'
import { plural, sprintDates, STATUS } from './words'

export function FinishSprint({ sprint, close, after }: { sprint: Sprint; close: () => void; after?: (next: number) => void }) {
  const { data, act } = useApp()
  const mine = data.tasks.filter(t => t.sprint_id === sprint.id)
  const left = mine.filter(t => t.status !== 'done')
  const others = data.sprints.filter(s => !s.finished && s.id !== sprint.id)
  const next = others.find(s => s.start > sprint.start)?.id ?? -1
  const [moves, setMoves] = useState<Record<number, number>>(() => Object.fromEntries(left.map(t => [t.id, next])))
  const finish = async () => {
    const r = await act(() => api<{ next: number }>('POST', `sprints/${sprint.id}/finish`, { moves }))
    if (r) { close(); after?.(r.next) }
  }
  return <Dialog title={`Finish ${sprint.name}?`} close={close}><div className="form">
    <p>{left.length ? `${plural(mine.length - left.length, 'task')} done, ${left.length} not done. Where should the rest go?` : 'Everything in it is done.'}</p>
    {left.length > 0 && <ul className="moves">{left.map(t => <li key={t.id}>
      <div><b>{t.title}</b><small className="soft">{data.projects.find(p => p.id === t.project_id)?.name}, {STATUS[t.status].toLowerCase()}</small></div>
      <select aria-label={`Move ${t.title} to`} value={moves[t.id] ?? next} onChange={e => setMoves({ ...moves, [t.id]: Number(e.target.value) })}>
        {others.map(s => <option key={s.id} value={s.id}>{s.name}</option>)}{next === -1 && <option value={-1}>A new sprint</option>}<option value={0}>No sprint</option>
      </select></li>)}</ul>}
    <div className="acts"><button className="main" onClick={finish}>Finish sprint</button><button onClick={close}>Not yet</button></div>
  </div></Dialog>
}

type Edit = { what: 'sprint' | 'drop sprint' | 'label' | 'drop label'; id: number } | null

export function Manage() {
  const { data, act } = useApp()
  const [edit, setEdit] = useState<Edit>(null)
  const [f, setF] = useState({ name: '', start: '', end: '' })
  const [problem, setProblem] = useState('')
  const [label, setLabel] = useState('')
  const [finish, setFinish] = useState<Sprint | null>(null)
  const is = (what: NonNullable<Edit>['what'], id: number) => edit?.what === what && edit.id === id
  const stop = () => { setEdit(null); setProblem('') }
  const open = (e: Edit, fields = f) => { setEdit(e); setF(fields); setProblem('') }
  const attempt = async (change: () => Promise<unknown>) => {
    try { await change(); await act(async () => {}); stop(); return true } catch (x) { setProblem((x as Error).message); return false }
  }
  const saveSprint = (id: number) => (e: FormEvent) => { e.preventDefault(); attempt(() => api(id ? 'PATCH' : 'POST', id ? `sprints/${id}` : 'sprints', f)) }
  const input = (k: keyof typeof f, type = 'text') => <input type={type} value={f[k]} onChange={e => { setF({ ...f, [k]: e.target.value }); setProblem('') }} />
  const form = (id: number) => <form onSubmit={saveSprint(id)}>
    <div className="grid"><Field label="Name">{input('name')}</Field><Field label="Starts">{input('start', 'date')}</Field><Field label="Ends">{input('end', 'date')}</Field></div>
    <div className="acts"><button className="main">{id ? 'Save changes' : 'Create sprint'}</button><button type="button" onClick={stop}>Cancel</button><span role="alert" className="problem">{problem}</span></div>
  </form>
  const newSprint = async () => { const s = await act(() => api<Sprint>('GET', 'next-sprint')); if (s) open({ what: 'sprint', id: 0 }, s) }
  const addLabel = async (e: FormEvent) => { e.preventDefault(); if (await attempt(() => api<Label>('POST', 'labels', { name: label }))) setLabel('') }

  return <>
    <a className="link" href="#/board">Back to the board</a>
    <h1>Sprints and labels</h1>
    <div className="manage">
      <section aria-label="Sprints">
        <header><h2>Sprints</h2><button className="main" onClick={newSprint}>New sprint</button></header>
        <ul className="rows">
          {is('sprint', 0) && <li>{form(0)}</li>}
          {data.sprints.toReversed().map(s => {
            const mine = data.tasks.filter(t => t.sprint_id === s.id), done = mine.filter(t => t.status === 'done').length
            if (is('sprint', s.id)) return <li key={s.id}>{form(s.id)}</li>
            if (is('drop sprint', s.id)) return <li key={s.id} className="ask"><b>Delete {s.name}?</b><p className="soft">{mine.length ? `Its ${plural(mine.length, 'task')} will stay, with no sprint.` : 'It has no tasks.'}</p><div className="acts"><button className="danger" onClick={() => attempt(() => api('DELETE', `sprints/${s.id}`))}>Delete sprint</button><button onClick={stop}>Keep it</button></div></li>
            return <li key={s.id} className="row"><div><a href={`#/board?sprint=${s.id}`}><b>{s.name}</b></a><small className="soft">{sprintDates(s, data.today)}</small></div><span className="soft">{mine.length ? `${done} of ${mine.length} done` : 'No tasks'}</span>
              <span>{!s.finished && s.start <= data.today && <button className="link" aria-label={`Finish ${s.name}`} onClick={() => setFinish(s)}>Finish</button>}<button className="link" aria-label={`Edit ${s.name}`} onClick={() => open({ what: 'sprint', id: s.id }, s)}>Edit</button><button className="link" aria-label={`Delete ${s.name}`} onClick={() => open({ what: 'drop sprint', id: s.id })}>Delete</button></span></li>
          })}
          {!data.sprints.length && !is('sprint', 0) && <li className="soft">No sprints. Your tasks work fine without them.</li>}
        </ul>
      </section>
      <section aria-label="Labels">
        <header><h2>Labels</h2></header>
        <ul className="rows">
          <li><form className="inline" onSubmit={addLabel}><input aria-label="New label" value={label} onChange={e => { setLabel(e.target.value); setProblem('') }} placeholder="New label" /><button className="main">Add</button></form>{!edit && <span role="alert" className="problem">{problem}</span>}</li>
          {data.labels.map(l => {
            const n = data.tasks.filter(t => t.labels.includes(l.id)).length
            if (is('label', l.id)) return <li key={l.id}><form className="inline" onSubmit={e => { e.preventDefault(); attempt(() => api('PATCH', `labels/${l.id}`, { name: f.name })) }}><input autoFocus aria-label="Label name" value={f.name} onChange={e => { setF({ ...f, name: e.target.value }); setProblem('') }} /><button className="main">Save</button><button type="button" onClick={stop}>Cancel</button></form><span role="alert" className="problem">{problem}</span></li>
            if (is('drop label', l.id)) return <li key={l.id} className="ask"><b>Delete {l.name}?</b><p className="soft">{n ? `It comes off ${plural(n, 'task')}. The tasks stay.` : 'No open tasks use it.'}</p><div className="acts"><button className="danger" onClick={() => attempt(() => api('DELETE', `labels/${l.id}`))}>Delete label</button><button onClick={stop}>Keep it</button></div></li>
            return <li key={l.id} className="row"><a href={`#/board?label=${l.id}`}><b>{l.name}</b></a><span className="soft">{plural(n, 'task')}</span><span><button className="link" aria-label={`Rename ${l.name}`} onClick={() => open({ what: 'label', id: l.id }, { ...f, name: l.name })}>Rename</button><button className="link" aria-label={`Delete ${l.name}`} onClick={() => open({ what: 'drop label', id: l.id })}>Delete</button></span></li>
          })}
        </ul>
      </section>
    </div>
    {finish && <FinishSprint sprint={finish} close={() => setFinish(null)} />}
  </>
}
