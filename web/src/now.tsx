import { useState, type ReactNode } from 'react'
import type { Sprint, Task } from './api'
import { Track, useApp } from './app'
import { FinishSprint } from './manage'
import { QuickAdd } from './quick'
import { ago, daysFrom, dueText, ended, isAgent, moment, plural, REPEAT } from './words'

function Check({ t }: { t: Task }) {
  const { data, setStatus } = useApp()
  const late = t.due !== '' && t.due < data.today
  return <li>
    <input type="checkbox" id={`t${t.id}`} checked={t.status === 'done'} onChange={() => setStatus(t, 'done')} aria-label={`Finish ${t.title}`} />
    <a href={`#/task/${t.id}`}>{t.title}</a>
    <span className="soft">
      {data.projects.find(p => p.id === t.project_id)?.name}
      {t.repeat && `, ${REPEAT[t.repeat]}`}
      {t.due && t.due !== data.today && <span className={late ? 'late' : ''}>, due {dueText(t.due, data.today)}</span>}
    </span>
  </li>
}

export function Now() {
  const { data } = useApp()
  const [finish, setFinish] = useState<Sprint | null>(null)
  const { today } = data
  const open = data.tasks.filter(t => t.status !== 'done')
  const needs = open.filter(t => t.needs).sort((a, b) => a.updated.localeCompare(b.updated))
  const over = data.sprints.filter(s => ended(s, today))
  const rest = open.filter(t => !t.needs)
  const agents = rest.filter(t => isAgent(t.assignee) && t.status === 'doing')
  const mine = rest.filter(t => !agents.includes(t))
  const byDue = (a: Task, b: Task) => a.due.localeCompare(b.due)
  const now = mine.filter(t => t.due && t.due <= today).sort(byDue)
  const doing = mine.filter(t => t.status === 'doing' && !now.includes(t))
  const next = mine.filter(t => t.due > today && daysFrom(today, t.due) <= 7 && !doing.includes(t)).sort(byDue)
  const other = mine.length - now.length - doing.length - next.length
  const name = (t: Task) => data.projects.find(p => p.id === t.project_id)?.name
  const count = needs.length + over.length
  const list = (title: string, tasks: Task[]): ReactNode => tasks.length > 0 && <section><h2>{title}</h2><ul className="checks">{tasks.map(t => <Check key={t.id} t={t} />)}</ul></section>

  return <div className="narrow">
    <QuickAdd />
    <h1>{count ? `${plural(count, 'thing')} need${count === 1 ? 's' : ''} you` : 'Nothing needs you'}</h1>
    {needs.map(t => <article key={t.id} className="needs">
      <div>
        <h3><a href={`#/task/${t.id}`}>{t.title}</a></h3>
        <p className="soft">{[name(t), isAgent(t.assignee) && t.assignee, 'since ' + moment(t.agent_seen || t.updated)].filter(Boolean).join(', ')}</p>
        <p>{t.needs === 'question' ? <>It asks: <b className="need">{t.question}</b></> : 'Ready for your review.'}</p>
      </div>
      <Track task={t} />
      <a className="button main" href={`#/task/${t.id}`}>{t.needs === 'question' ? 'Answer' : 'Review'}</a>
    </article>)}
    {over.map(s => <article key={s.id} className="needs">
      <div><h3>{s.name} has ended</h3><p>{plural(open.filter(t => t.sprint_id === s.id).length, 'task')} not done. Choose where they go.</p></div>
      <button className="main" onClick={() => setFinish(s)}>Finish sprint</button>
    </article>)}
    {agents.length > 0 && <section><h2>Working without you</h2>{agents.map(t => <article key={t.id} className="needs calm">
      <div><a href={`#/task/${t.id}`}>{t.title}</a><p className="soft">{name(t)}, {t.assignee}, active {t.agent_seen ? ago(t.agent_seen) : 'soon'}</p></div>
      <Track task={t} />
    </article>)}</section>}
    {list('Today', now)}
    {list('In progress', doing)}
    {list('Next 7 days', next)}
    {open.length === 0 && <p>Type your first task in the box above. End it with a day, “every week”, or #project if you like.</p>}
    {other > 0 && <p className="more"><a href="#/board">{plural(other, 'other task')} on the board</a></p>}
    {finish && <FinishSprint sprint={finish} close={() => setFinish(null)} />}
  </div>
}
