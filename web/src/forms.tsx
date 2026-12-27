import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { api, type Agent, type Folders, type Label, type Patch, type Project, type Saved, type Task } from './api'
import { go, RepoIcon, useApp } from './app'
import { capital, current, isAgent, STATUS } from './words'

export function Dialog({ title, close, children, side }: { title: string; close: () => void; children: ReactNode; side?: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => { ref.current?.showModal() }, [])
  return <dialog ref={ref} aria-label={title} onClose={close} onCancel={close}>
    <header><h2>{title}</h2>{side}</header>
    {children}
  </dialog>
}

export function Pick<T extends string>({ label, value, options, set }: { label: string; value: T; options: [T, string][]; set: (v: T) => void }) {
  return <div role="group" aria-label={label} className="pick">{options.map(([v, name]) => <button type="button" key={v} aria-pressed={v === value} onClick={() => set(v)}>{name}</button>)}</div>
}

export const Field = ({ label, children }: { label: string; children: ReactNode }) => <label className="field"><span>{label}</span>{children}</label>

export function TaskForm({ task, preset, close }: { task?: Task; preset?: Partial<Task>; close: () => void }) {
  const { data, act, say, route } = useApp()
  const [f, setF] = useState(() => {
    const life = data.projects.find(p => p.slug === 'life')
    const here = preset?.project_id ?? data.projects.find(p => p.slug === route.query.get('project'))?.id
    const base = task ?? {
      kind: 'task', title: '', details: '', status: 'todo', priority: '', due: '', repeat: '', assignee: '', labels: [], blocked_by: [],
      project_id: here ?? (life ?? data.projects[0]).id,
      sprint_id: preset?.sprint_id ?? (here && here !== life?.id ? data.sprints.find(s => current(s, data.today))?.id ?? 0 : 0),
    } as unknown as Task
    const { kind, title, details, status, priority, due, repeat, assignee, labels, blocked_by, project_id, sprint_id } = base
    return { kind, title, details, status, priority, due, repeat, assignee, labels, blocked_by, project_id, sprint_id }
  })
  const [problem, setProblem] = useState('')
  const [asking, setAsking] = useState(false)
  const [label, setLabel] = useState('')
  const [saving, setSaving] = useState(false)
  const set = <K extends keyof typeof f>(k: K, v: (typeof f)[K]) => { setF(x => ({ ...x, [k]: v })); setProblem('') }
  const word = f.kind

  const save = async (e: FormEvent) => {
    e.preventDefault()
    if (saving) return
    setSaving(true)
    // Send only what changed, so an agent's work in the meantime isn't undone.
    const body: Patch = task ? Object.fromEntries(Object.entries(f).filter(([k, v]) => JSON.stringify(v) !== JSON.stringify(task[k as keyof Task]))) : { ...f, status: undefined }
    try {
      const saved = task ? await api<Saved>('PATCH', `tasks/${task.id}`, body) : await api<Saved>('POST', 'tasks', body)
      await act(async () => {})
      close()
      if (!task) say({ text: `Added: ${saved.task.title}`, undo: () => api('DELETE', `tasks/${saved.task.id}`) })
    } catch (x) {
      setProblem((x as Error).message)
      setSaving(false)
    }
  }
  const addLabel = async () => {
    const name = label.trim()
    if (!name) return
    let l = data.labels.find(x => x.name.toLowerCase() === name.toLowerCase())
    if (!l) {
      try { l = await api<Label>('POST', 'labels', { name }) } catch (x) { setProblem((x as Error).message); return }
      await act(async () => {})
    }
    if (!f.labels.includes(l.id)) set('labels', [...f.labels, l.id])
    setLabel('')
  }
  const remove = async () => {
    try { await api('DELETE', `tasks/${task!.id}`) } catch (x) { setProblem((x as Error).message); setAsking(false); return }
    close()
    if (route.page === 'task') go('/board') // leave its page before it reloads
    await act(async () => {})
    say({ text: `Deleted: ${task!.title}` })
  }
  const people: [string, string][] = [['', 'Decide later'], ['you', 'You'], ...data.agents.map(a => [a.name, a.name] as [string, string])]
  const blockers = data.tasks.filter(t => t.status !== 'done' && t.id !== task?.id && !f.blocked_by.includes(t.id))

  return <Dialog title={`${task ? 'Edit' : 'New'} ${word}`} close={close} side={<Pick label="Type" value={f.kind} options={[['task', 'Task'], ['issue', 'Issue']]} set={v => set('kind', v)} />}>
    <form onSubmit={save}>
      <Field label="Title"><input autoFocus value={f.title} onChange={e => set('title', e.target.value)} placeholder={word === 'issue' ? 'Login fails on slow connections' : 'Add password reset email'} /></Field>
      <Field label={word === 'issue' ? 'What goes wrong, and how to see it' : 'Details'}><textarea rows={3} value={f.details} onChange={e => set('details', e.target.value)} /></Field>
      <div className="grid">
        <Field label="Project"><select value={f.project_id} onChange={e => set('project_id', Number(e.target.value))}>{data.projects.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}</select></Field>
        <Field label="Priority"><select value={f.priority} onChange={e => set('priority', e.target.value)}>{['', 'high', 'medium', 'low'].map(p => <option key={p} value={p}>{capital(p) || 'None'}</option>)}</select></Field>
        <Field label="Due"><input type="date" value={f.due} onChange={e => set('due', e.target.value)} /></Field>
        <Field label="Repeats"><select value={f.repeat} onChange={e => set('repeat', e.target.value)}><option value="">Never</option><option value="day">Every day</option><option value="weekday">Every weekday</option><option value="week">Every week</option><option value="month">Every month</option></select></Field>
        <Field label="Sprint"><select value={f.sprint_id} onChange={e => set('sprint_id', Number(e.target.value))}><option value={0}>No sprint</option>{data.sprints.filter(s => !s.finished || s.id === f.sprint_id).map(s => <option key={s.id} value={s.id}>{s.name}</option>)}</select></Field>
        {task && <Field label="Status"><select value={f.status} onChange={e => set('status', e.target.value as Task['status'])}>{Object.entries(STATUS).map(([v, n]) => <option key={v} value={v}>{n}</option>)}</select></Field>}
        <Field label="Waits for"><select value="" onChange={e => set('blocked_by', [...f.blocked_by, Number(e.target.value)])}><option value="">{f.blocked_by.length ? 'Add another task' : 'Nothing'}</option>{blockers.map(t => <option key={t.id} value={t.id}>{t.title}</option>)}</select></Field>
      </div>
      {f.blocked_by.length > 0 && <div className="pick">{f.blocked_by.map(id => { const name = data.tasks.find(t => t.id === id)?.title ?? `Task ${id}`; return <button type="button" key={id} aria-label={`Don't wait for ${name}`} onClick={() => set('blocked_by', f.blocked_by.filter(x => x !== id))}>{name} ×</button> })}</div>}
      <div className="field"><span>Labels</span>
        <div className="pick">
          {data.labels.map(l => { const on = f.labels.includes(l.id); return <button type="button" key={l.id} aria-pressed={on} onClick={() => set('labels', on ? f.labels.filter(x => x !== l.id) : [...f.labels, l.id])}>{l.name}</button> })}
          <input aria-label="New label" value={label} onChange={e => setLabel(e.target.value)} placeholder="New label, then Return" onKeyDown={e => { if (e.key === 'Enter') { e.preventDefault(); if (!e.nativeEvent.isComposing) addLabel() } }} />
        </div>
      </div>
      <div className="field"><span>Who does it</span><Pick label="Who does it" value={f.assignee} options={people} set={v => set('assignee', v)} />
        {isAgent(f.assignee) && <small className="soft">{f.assignee} sees it with: st task list --mine</small>}</div>
      {asking ? <div className="ask"><b>Delete this {word}?</b><p className="soft">Its comments go too. This can't be undone.</p><div className="acts"><button type="button" className="danger" onClick={remove}>Delete {word}</button><button type="button" onClick={() => setAsking(false)}>Keep it</button></div></div>
        : <div className="acts"><button className="main" disabled={saving}>{task ? 'Save changes' : `Create ${word}`}</button><button type="button" className="plain" onClick={close}>Cancel</button><span role="alert" className="problem">{problem}</span>{task && <button type="button" className="plain danger end" onClick={() => setAsking(true)}>Delete</button>}</div>}
    </form>
  </Dialog>
}

function ChooseRepo({ start, choose }: { start: string; choose: (path: string, name: string) => void }) {
  const [at, setAt] = useState<Folders | null>(null)
  const [problem, setProblem] = useState('')
  const show = async (path: string) => {
    try { setAt(await api<Folders>('GET', `folders?path=${encodeURIComponent(path)}`)); setProblem('') } catch (x) { setProblem((x as Error).message) }
  }
  useEffect(() => { show(start) }, [])
  return <div className="browse" role="group" aria-label="Choose a git repo">
    {at && <><header><button type="button" disabled={!at.parent} onClick={() => show(at.parent)}>Up</button><span className="path">{at.path}</span></header>
      <ul key={at.path}>{at.folders.map(f => <li key={f.path}>
        <button type="button" onClick={() => f.repo ? choose(f.path, f.name) : show(f.path)}><span className="cut">{f.name}</span>{f.repo ? <><RepoIcon /><small>Choose</small></> : <small className="soft" aria-hidden="true">Open</small>}</button>
      </li>)}
      {!at.folders.length && <li className="soft">No folders in here.</li>}</ul></>}
    <p role="alert" className="problem">{problem}</p>
  </div>
}

export function ProjectDialog({ project, close }: { project?: Project; close: () => void }) {
  const { act } = useApp()
  const [name, setName] = useState(project?.name ?? '')
  const [repo, setRepo] = useState(project?.repo ?? '')
  const [browsing, setBrowsing] = useState(false)
  const [problem, setProblem] = useState('')
  const save = async (e: FormEvent) => {
    e.preventDefault()
    try {
      const p = await api<Project>(project ? 'PATCH' : 'POST', project ? `projects/${project.id}` : 'projects', { name, repo })
      await act(async () => {})
      close()
      go(`/board?project=${encodeURIComponent(p.slug)}`)
    } catch (x) { setProblem((x as Error).message) }
  }
  const remove = async () => {
    try { await api('DELETE', `projects/${project!.id}`); await act(async () => {}); close(); go('/board') } catch (x) { setProblem((x as Error).message) }
  }
  return <Dialog title={project ? 'Edit project' : 'New project'} close={close}><form onSubmit={save}>
    <Field label="Name"><input autoFocus value={name} onChange={e => { setName(e.target.value); setProblem('') }} placeholder="my-app" /></Field>
    <div className="with"><Field label="Folder of its git repo (optional)"><input value={repo} onChange={e => { setRepo(e.target.value); setProblem('') }} placeholder="~/Workspace/my-app" /></Field>
      <button type="button" aria-expanded={browsing} onClick={() => setBrowsing(!browsing)}>Browse</button></div>
    {browsing && <ChooseRepo start={repo} choose={(path, folder) => { setRepo(path); if (!name.trim()) setName(folder); setBrowsing(false); setProblem('') }} />}
    <div className="acts"><button className="main">{project ? 'Save changes' : 'Create project'}</button><button type="button" className="plain" onClick={close}>Cancel</button><span role="alert" className="problem">{problem}</span>
      {project && <button type="button" className="plain danger end" onClick={remove}>Delete</button>}</div>
  </form></Dialog>
}

export function AgentDialog({ agent, close }: { agent?: Agent; close: () => void }) {
  const { act } = useApp()
  const [name, setName] = useState('')
  const [finish, setFinish] = useState(false)
  const [made, setMade] = useState<{ agent: Agent; key: string } | null>(null)
  const [problem, setProblem] = useState('')
  const [asking, setAsking] = useState(false)
  const add = async (e: FormEvent) => {
    e.preventDefault()
    try { const r = await api<{ agent: Agent; key: string }>('POST', 'agents', { name, can_finish: finish }); setMade(r); await act(async () => {}) } catch (x) { setProblem((x as Error).message) }
  }
  if (made) return <Dialog title={`${made.agent.name} is ready`} close={close}><div className="form">
    <p>Set this key where {made.agent.name} runs. It's shown only once.</p>
    <pre>export SIDETRACK_KEY={made.key}</pre>
    <p>Then add this to the repo's AGENTS.md or CLAUDE.md:</p>
    <pre>{`Track your work with the st command.
- See your tasks: st task list --mine
- Before starting: st task show <id>, then st task start <id>
- After each step: st task comment <id> "what changed"
- If you need a decision: st task ask <id> "question"
- When finished: st task review <id> "what you did"`}</pre>
    <div className="acts"><button className="main" onClick={close}>Done</button></div>
  </div></Dialog>
  if (agent) return <Dialog title={agent.name} close={close}><div className="form">
    <p>{agent.can_finish ? 'It can finish tasks by itself.' : 'It hands work to you for review and can\'t finish tasks by itself.'}</p>
    {asking ? <div className="ask"><b>Remove {agent.name}?</b><p className="soft">Its key stops working and its open tasks have no one on them. Its comments stay.</p><div className="acts"><button className="danger" onClick={async () => { if (await act(() => api('DELETE', `agents/${agent.id}`))) close() }}>Remove agent</button><button onClick={() => setAsking(false)}>Keep it</button></div></div>
      : <div className="acts"><a className="button main" href={`#/board?who=${encodeURIComponent(agent.name)}`}>See its tasks</a><button className="plain" onClick={close}>Close</button><button className="plain danger end" onClick={() => setAsking(true)}>Remove</button></div>}
  </div></Dialog>
  return <Dialog title="Add an agent" close={close}><form onSubmit={add}>
    <Field label="Name"><input autoFocus value={name} onChange={e => { setName(e.target.value); setProblem('') }} placeholder="Codex" /></Field>
    <label className="tick"><input type="checkbox" checked={finish} onChange={e => setFinish(e.target.checked)} />Let it finish tasks without my review</label>
    <div className="acts"><button className="main">Add agent</button><button type="button" className="plain" onClick={close}>Cancel</button><span role="alert" className="problem">{problem}</span></div>
  </form></Dialog>
}
