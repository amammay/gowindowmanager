import {token} from '@githubnext/projections-sdk/kit'
import {ContentView, EmptyDomain, EntityCard, Fact, Facts, Group, Identifier, Text, ValueChange} from '@githubnext/projections-sdk/kit/react'
import type {RendererProps, ViewOptions} from '@githubnext/projections-sdk/kit/react'
import type {Extraction} from '@githubnext/projections-sdk/kit'
import {cardProps, useItems} from './items.js'
import type {Item} from './items.js'

export const options: ViewOptions = {
  nouns: {
    controller: {singular: 'controller', plural: 'controllers'},
    source: {singular: 'native source', plural: 'native sources'},
    loop: false,
    // Drawn as the order of the rows and as each row's source.
    then: false,
    feeds: false,
  },
}

/** The controllers in the order a pass polls them, following the `then` links from the wait. */
function pollOrder(extraction: Extraction): string[] {
  const next = new Map(extraction.relationships.filter(link => link.kind === 'then').map(link => [link.from, link.to]))
  const order: string[] = []
  for (let at = next.get('loop:listener'); at && !order.includes(at); at = next.get(at)) order.push(at)
  return order
}

/** After's order, with each controller only Before had put back after the one it followed. */
function unionOrder(init: RendererProps['init']): string[] {
  if (init.mode === 'extraction') return pollOrder(init.extraction)
  const order = pollOrder(init.after)
  const before = pollOrder(init.before)
  before.forEach((id, index) => {
    if (!order.includes(id)) order.splice(index === 0 ? 0 : order.indexOf(before[index - 1]!) + 1, 0, id)
  })
  return order
}

/** The sources that feed each item, in either revision. */
function feeders(init: RendererProps['init']): Map<string, string[]> {
  const out = new Map<string, string[]>()
  for (const extraction of init.mode === 'extraction' ? [init.extraction] : [init.before, init.after]) {
    for (const link of extraction.relationships) {
      if (link.kind !== 'feeds') continue
      const ids = out.get(link.to) ?? []
      if (!ids.includes(link.from)) out.set(link.to, [...ids, link.from].sort())
    }
  }
  return out
}

const wake = (value: unknown) => (value === true ? 'Wakes the loop' : 'Waits for the next pass')
const deadline = (value: unknown) => (value === true ? 'Cuts the wait short' : 'None')
const yes = (value: unknown) => (value === true ? 'Yes' : 'No')
const plain = (value: unknown) => (value === undefined ? undefined : String(value))

/** A field in words, or its old and new words in the diff. */
function Words({item, name, say}: {item: Item; name: string; say: (value: unknown) => string | undefined}) {
  const change = item.changed.get(name)
  if (change) return <ValueChange variant="text" before={say(change.before)} after={say(change.after)} limit={200} />
  return <>{say(item.entity.data?.[name])}</>
}

function SourceCard({item, props}: {item: Item; props: RendererProps}) {
  return (
    <EntityCard {...cardProps(item, props)} label={item.entity.label} titleFont="code" kind="Native source">
      <Facts>
        <Fact label="When it queues work">
          <Words item={item} name="wakesLoop" say={wake} />
        </Fact>
      </Facts>
    </EntityCard>
  )
}

function LoopCard({item, props}: {item: Item; props: RendererProps}) {
  return (
    <EntityCard {...cardProps(item, props)} label="Wait for the next shortcut, wake or deadline" kind="Start of every pass">
      <Facts>
        <Fact label="Longest idle wait">
          <Words item={item} name="idleWait" say={plain} />
        </Fact>
        <Fact label="Pace while a controller is busy">
          <Words item={item} name="pollingPace" say={plain} />
        </Fact>
      </Facts>
    </EntityCard>
  )
}

function ControllerCard({item, step, props}: {item: Item; step: number; props: RendererProps}) {
  const {data = {}} = item.entity
  const has = (name: string) => data[name] !== undefined || item.changed.has(name)
  return (
    <EntityCard
      {...cardProps(item, props)}
      label={item.entity.label}
      kind={`Polled ${step}`}
      {...(data.type ? {subtitle: String(data.type), subtitleFont: 'code' as const} : {})}
    >
      <Facts>
        <Fact label="Deadline">
          <Words item={item} name="deadline" say={deadline} />
        </Fact>
        {has('wakesFor') && (
          <Fact label="Due for">
            <Words item={item} name="wakesFor" say={plain} />
          </Fact>
        )}
        {has('pollsWhileActive') && (
          <Fact label="Keeps the polling pace while active">
            <Words item={item} name="pollsWhileActive" say={yes} />
          </Fact>
        )}
        {has('performsActions') && (
          <Fact label="Holds the action session">
            <Words item={item} name="performsActions" say={yes} />
          </Fact>
        )}
        {item.changed.has('type') && (
          <Fact label="Type" font="code">
            <Words item={item} name="type" say={plain} />
          </Fact>
        )}
      </Facts>
    </EntityCard>
  )
}

/**
 * One pass of the listener, top to bottom: the wait, then every controller in the order poll services it. The native
 * source that queues work for a row stands at its left; a source that feeds several rows has its card on the first.
 */
export function View(props: RendererProps) {
  const items = new Map(useItems(props).map(item => [item.entity.id, item]))
  if (!items.size) return <EmptyDomain>No listener runtime at this revision.</EmptyDomain>
  const sourcesOf = feeders(props.init)
  const order = unionOrder(props.init)
  const drawn = new Set<string>()
  const row = (id: string, step: number) => {
    const item = items.get(id)
    if (!item) return null
    return (
      <div
        key={id}
        style={{
          display: 'flex',
          flexWrap: 'wrap',
          gap: token.space(3),
          alignItems: 'start',
        }}
      >
        <div style={{display: 'grid', gap: token.space(2), flex: '2 1 18rem', minWidth: 0}}>
          {(sourcesOf.get(id) ?? []).map(source => {
            const card = items.get(source)
            if (!card) return null
            if (drawn.has(source)) {
              return (
                <Text key={source} variant="meta">
                  Also fed by <Identifier>{card.entity.label}</Identifier>, above
                </Text>
              )
            }
            drawn.add(source)
            return <SourceCard key={source} item={card} props={props} />
          })}
          {!sourcesOf.has(id) && <Text variant="meta">No native source</Text>}
        </div>
        <div style={{flex: '3 1 18rem', minWidth: 0}}>
          {step === 0 ? <LoopCard item={item} props={props} /> : <ControllerCard item={item} step={step} props={props} />}
        </div>
      </div>
    )
  }
  return (
    <ContentView>
      <Group title="One pass of the listener" meta="what queues the work, then who is polled">
        <div style={{display: 'grid', gap: token.space(4)}}>
          {row('loop:listener', 0)}
          {order.map((id, index) => row(id, index + 1))}
        </div>
      </Group>
    </ContentView>
  )
}
