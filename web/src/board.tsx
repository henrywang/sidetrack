import { useEffect, useState, type DragEvent } from 'react'
import { api, type Project, type Repo, type Status, type Task } from './api'
import { go, Track, useApp } from './app'
import { FinishSprint } from './manage'
import { ProjectDialog } from './forms'
import { QuickAdd } from './quick'
import { ago, capital, dueText, isAgent, moment, plural, REPEAT, sprintDates, STATUS, whoLine } from './words'

const COLUMNS = Object.keys(STATUS) as Status[]

export function Board() {
  const { data, route, moveTask, older, editTask } = useApp()
  const [drag, setDrag] = useState<Task | null>(null)
  const [spot, setSpot] = useState<{ status: Status; before: number } | null>(null)
  const [dialog, setDialog] = useState<'finish' | 'project' | null>(null)
  const q = route.query
  const set = (name: string, value: string) => {
    const next = new URLSearchParams(q)
    if (value) next.set(name, value); else next.delete(name)
    go('/board' + (next.size ? '?' + next : ''))
  }
  const project = data.projects.find(p => p.slug === q.get('project'))
  const sprintId = q.get('sprint') ?? ''
  const sprint = data.sprints.find(s => String(s.id) === sprintId)
  const kind = q.get('type') ?? '', label = Number(q.get('label')) || 0, who = q.get('who') ?? '', view = q.get('view') === 'list' ? 'list' : 'board'

  const inSprint = (t: Task) => (!project || t.project_id === project.id) && (!sprintId || (sprintId === 'none' ? !t.sprint_id : t.sprint_id === sprint?.id))
  const shown = data.tasks.filter(t => inSprint(t) && (!kind || t.kind === kind) && (!label || t.labels.includes(label))
    && (!who || (who === 'you' ? !isAgent(t.assignee) : who === 'agents' ? isAgent(t.assignee) : t.assignee === who)))
  const planned = data.tasks.filter(inSprint)
  const finished = planned.filter(t => t.status === 'done').length
  const hidden = data.finished - data.tasks.filter(t => t.status === 'done').length

  const drop = (e: DragEvent) => {
    e.preventDefault()
    if (drag && spot && spot.before !== drag.id) moveTask(drag, spot.status, spot.before)
    setDrag(null); setSpot(null)
  }
  // The dragged card goes before the first card whose middle is below the pointer.
  const over = (status: Status) => (e: DragEvent<HTMLElement>) => {
    if (!drag) return
    e.preventDefault()
    const cards = [...e.currentTarget.querySelectorAll<HTMLElement>('[data-id]')]
    const below = cards.find(c => { const b = c.getBoundingClientRect(); return e.clientY < b.top + b.height / 2 })
    const before = Number(below?.dataset.id) || 0
    if (spot?.status !== status || spot.before !== before) setSpot({ status, before })
  }

  return <>
    <QuickAdd project={project?.id} sprint={sprint && !sprint.finished ? sprint.id : 0} />
    <header className="bar">
      <h1>{project?.name ?? 'Board'}</h1>
      {project && <button className="link" onClick={() => setDialog('project')}>Edit project</button>}
      <a className="link" href="#/plan">Sprints and labels</a>
      <span className="space" />
      <select aria-label="Sprint" value={sprintId} onChange={e => set('sprint', e.target.value)}>
        <option value="">All sprints</option>{data.sprints.map(s => <option key={s.id} value={s.id}>{s.name}{s.finished ? ' (finished)' : ''}</option>)}<option value="none">No sprint</option>
      </select>
      <select aria-label="Type" value={kind} onChange={e => set('type', e.target.value)}><option value="">Tasks and issues</option><option value="task">Tasks only</option><option value="issue">Issues only</option></select>
      <select aria-label="Label" value={label || ''} onChange={e => set('label', e.target.value)}><option value="">Any label</option>{data.labels.map(l => <option key={l.id} value={l.id}>{l.name}</option>)}</select>
      <select aria-label="Who is working on it" value={who} onChange={e => set('who', e.target.value)}><option value="">Anyone</option><option value="you">You</option><option value="agents">Agents</option>{data.agents.map(a => <option key={a.id}>{a.name}</option>)}</select>
      <div className="switch"><button aria-pressed={view === 'board'} onClick={() => set('view', '')}>Board</button><button aria-pressed={view === 'list'} onClick={() => set('view', 'list')}>List</button></div>
    </header>
    {project?.repo && <RepoInfo key={project.id + project.repo} project={project} />}

    {sprint && <section className="strip" aria-label="Sprint progress">
      <div><span><b>{sprint.name}</b> <span className="soft">{sprintDates(sprint, data.today)}</span></span>
        <span className="soft">{finished} of {planned.length} done{!sprint.finished && sprint.start <= data.today && <button onClick={() => setDialog('finish')}>Finish sprint</button>}</span></div>
      <progress max={planned.length || 1} value={finished} aria-label="Tasks done" />
    </section>}

    {view === 'board' ? <div className="columns" onDragLeave={e => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setSpot(null) }}>
      {COLUMNS.map(status => {
        const tasks = shown.filter(t => t.status === status)
        const here = drag && spot?.status === status
        return <section key={status} aria-label={STATUS[status]} className={here ? 'over' : ''} onDragOver={over(status)} onDrop={drop}>
          <h2>{STATUS[status]}<span>{tasks.length}</span></h2>
          {tasks.map(t => <Card key={t.id} t={t} fade={drag?.id === t.id} mark={!!here && spot.before === t.id && drag.id !== t.id}
            start={() => setDrag(t)} end={() => { setDrag(null); setSpot(null) }} />)}
          {here && spot.before === 0 && <div className="mark" />}
          {!tasks.length && !here && <p className="soft">Nothing here.</p>}
          {status === 'done' && hidden > 0 && <button className="link" onClick={older}>Show older</button>}
        </section>
      })}
    </div> : <List tasks={shown} edit={editTask} more={hidden > 0 ? older : undefined} />}

    {dialog === 'finish' && sprint && <FinishSprint sprint={sprint} close={() => setDialog(null)} after={next => set('sprint', next ? String(next) : '')} />}
    {dialog === 'project' && project && <ProjectDialog project={project} close={() => setDialog(null)} />}
  </>
}

function RepoInfo({ project }: { project: Project }) {
  const [repo, setRepo] = useState<Repo | null>(null)
  const [problem, setProblem] = useState('')
  // Git changes don't show up in Sidetrack's own data, so look again when the person comes back.
  useEffect(() => {
    let left = false
    const read = async () => {
      if (document.hidden) return
      try {
        const r = await api<Repo>('GET', `projects/${project.id}/repo`)
        if (!left) { setRepo(r); setProblem('') }
      } catch (x) { if (!left) setProblem((x as Error).message) }
    }
    read()
    addEventListener('focus', read)
    document.addEventListener('visibilitychange', read)
    return () => { left = true; removeEventListener('focus', read); document.removeEventListener('visibilitychange', read) }
  }, [project.id])

  return <section className="git" aria-label="Git repo">
    <p className="path">{project.repo}</p>
    {problem ? <p role="alert" className="problem">{problem}</p> : repo && <>
      <p className="meta"><b>{repo.branch || 'No branch checked out'}</b>
        <span>{repo.changed ? plural(repo.changed, 'uncommitted file') : 'No uncommitted files'}</span>
        {repo.branch && !repo.upstream && repo.commits.length > 0 && <span>Not pushed yet</span>}
        {repo.ahead > 0 && <span>{plural(repo.ahead, 'commit')} to push</span>}
        {repo.behind > 0 && <span>{plural(repo.behind, 'commit')} to pull</span>}
        {repo.web && <a className="link" href={repo.web} target="_blank" rel="noreferrer">{repo.web.replace('https://', '')}</a>}</p>
      {repo.commits.length ? <details><summary>Recent commits</summary>
        <ul className="rows">{repo.commits.map(c => <li key={c.hash} className="row"><div><b>{c.title}</b><small className="soft">{c.author}, {ago(c.when)}</small></div><code>{c.hash}</code></li>)}</ul>
      </details> : <p className="soft">No commits yet.</p>}
    </>}
  </section>
}

function Meta({ t }: { t: Task }) {
  const { data } = useApp()
  const due = t.due && t.status !== 'done'
  return <span className="meta">
    {t.kind === 'issue' && <span className="tag">Issue</span>}
    <span>{data.projects.find(p => p.id === t.project_id)?.name}</span>
    {t.priority && <span className={t.priority}>{capital(t.priority)}</span>}
    {due && <span className={t.due < data.today ? 'late' : ''}>Due {dueText(t.due, data.today)}</span>}
    {t.repeat && <span>{capital(REPEAT[t.repeat])}</span>}
    {t.labels.map(id => <span key={id} className="chip">{data.labels.find(l => l.id === id)?.name}</span>)}
  </span>
}

function Card({ t, fade, mark, start, end }: { t: Task; fade: boolean; mark: boolean; start: () => void; end: () => void }) {
  const { data } = useApp()
  const who = whoLine(t, data.tasks)
  return <>
    {mark && <div className="mark" />}
    <a className={'card' + (fade ? ' fade' : '')} data-id={t.id} href={`#/task/${t.id}`} draggable onDragEnd={end}
      onDragStart={e => { e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', t.title); start() }}>
      <span className="title">{t.title}</span>
      <Meta t={t} />
      <Track task={t} />
      {who && <span className={t.needs ? 'who need' : 'who'}>{who}</span>}
      {t.status === 'done' && <span className="who">Finished {moment(t.done)}</span>}
    </a>
  </>
}

function List({ tasks, edit, more }: { tasks: Task[]; edit: (t: Task) => void; more?: () => void }) {
  const { data } = useApp()
  const order = [...tasks].sort((a, b) => COLUMNS.indexOf(a.status) - COLUMNS.indexOf(b.status))
  if (!tasks.length) return <p className="soft">No tasks match these filters.</p>
  return <>
    <div className="scroll"><table>
      <thead><tr>{['Task', 'Type', 'Project', 'Status', 'Priority', 'Due', 'Sprint', 'Working on it'].map(h => <th key={h} scope="col">{h}</th>)}<td /></tr></thead>
      <tbody>{order.map(t => <tr key={t.id}>
        <th scope="row"><a href={`#/task/${t.id}`}>{t.title}</a> {t.labels.map(id => <span key={id} className="chip">{data.labels.find(l => l.id === id)?.name}</span>)}</th>
        <td>{capital(t.kind)}</td><td>{data.projects.find(p => p.id === t.project_id)?.name}</td><td>{STATUS[t.status]}</td><td>{capital(t.priority)}</td>
        <td className={t.status !== 'done' && t.due && t.due < data.today ? 'late' : ''}>{t.due && capital(dueText(t.due, data.today))}{t.repeat && `, ${REPEAT[t.repeat]}`}</td>
        <td><SprintPick t={t} /></td>
        <td className={t.needs ? 'need' : 'soft'}>{whoLine(t, data.tasks) || (t.status === 'done' ? 'Finished ' + moment(t.done) : t.assignee === 'you' ? 'You' : '')}</td>
        <td><button className="link" aria-label={`Edit ${t.title}`} onClick={() => edit(t)}>Edit</button></td>
      </tr>)}</tbody>
    </table></div>
    {more && <button className="link" onClick={more}>Show older</button>}
  </>
}

function SprintPick({ t }: { t: Task }) {
  const { data, act } = useApp()
  return <select aria-label={`Sprint for ${t.title}`} value={t.sprint_id} onChange={e => act(() => api('PATCH', `tasks/${t.id}`, { sprint_id: Number(e.target.value) }))}>
    {data.sprints.filter(s => !s.finished || s.id === t.sprint_id).map(s => <option key={s.id} value={s.id}>{s.name}</option>)}<option value={0}>None</option>
  </select>
}
