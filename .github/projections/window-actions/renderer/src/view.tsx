import {token} from '@githubnext/projections-sdk/kit'
import {ContentView, EmptyDomain, EntityCard, Fact, Facts, Group, ValueChange} from '@githubnext/projections-sdk/kit/react'
import type {RendererProps, ViewOptions} from '@githubnext/projections-sdk/kit/react'
import {cardProps, useItems} from './items.js'
import type {Item} from './items.js'

export const options: ViewOptions = {
  scope: {layout: 'subset'},
  nouns: {action: {singular: 'action', plural: 'actions'}},
}

/** x, y, width and height as fractions of the screen. */
type Frame = [number, number, number, number]

// The order a person meets the families in: the everyday ones, then finer and finer grids, then what isn't a frame.
const families = [
  'Halves', 'Corners', 'Maximize', 'Thirds', 'Fourths', 'Vertical thirds', 'Corner thirds', 'Center and move', 'Resize',
  'Sixths', 'Eighths', 'Ninths', 'Twelfths', 'Sixteenths', 'Vertical sixths', 'Vertical eighths',
  'Displays', 'Many windows', 'Stacked windows', 'Todo',
]

// Families whose result depends on where the window was: their pictures show the sample window too.
const relative = new Set(['Center and move', 'Resize'])
// The extractor's sample window.
const sample: Frame = [0.1, 0.1, 0.6, 0.6]

function frame(value: unknown): Frame | undefined {
  return Array.isArray(value) && value.length === 4 ? (value as Frame) : undefined
}

/** One screen with the window frame the action gives it. */
function Screen({x, width, height, now, was, from}: {x: number; width: number; height: number; now: Frame; was?: Frame | undefined; from?: Frame | undefined}) {
  // A frame larger than the screen (specified, at its default size) is drawn to the screen's edges.
  const clamp = (value: number) => Math.min(1, Math.max(0, value))
  const box = ([left, top, w, h]: Frame) => ({
    x: x + 1 + clamp(left) * width,
    y: 1 + clamp(top) * height,
    width: (clamp(left + w) - clamp(left)) * width,
    height: (clamp(top + h) - clamp(top)) * height,
  })
  return (
    <>
      <rect x={x + 1} y={1} width={width} height={height} rx={2} fill={token.color('surface-inset')} stroke={token.color('border-emphasis')} />
      <rect {...box(now)} rx={1} fill={token.color('fg-muted')} fillOpacity={0.4} stroke={token.color('fg-muted')} />
      {from && <rect {...box(from)} fill="none" stroke={token.color('fg')} strokeDasharray="2 2" />}
      {was && <rect {...box(was)} fill="none" stroke={token.color('fg')} strokeDasharray="4 2" />}
    </>
  )
}

/** `last` insets it from the card's foot, which a comparison's status band does itself. The action on a landscape and on a portrait screen: thirds, fourths and grids turn with the screen. */
function Screens({item, last}: {item: Item; last: boolean}) {
  const landscape = frame(item.entity.data?.landscape)
  const portrait = frame(item.entity.data?.portrait)
  if (!landscape || !portrait) return null
  const from = relative.has(String(item.entity.data?.family)) ? sample : undefined
  return (
    <svg viewBox="0 0 128 56" width={128} height={56} aria-hidden="true" style={{display: 'block', margin: `${token.space(2)} ${token.space(3)} ${last ? token.space(2) : 0}`}}>
      <Screen x={0} width={81} height={54} now={landscape} was={frame(item.changed.get('landscape')?.before)} from={from} />
      <Screen x={89} width={36} height={54} now={portrait} was={frame(item.changed.get('portrait')?.before)} from={from} />
    </svg>
  )
}

function text(value: unknown): string | undefined {
  const parts = frame(value)
  if (parts) return parts.map(part => `${Math.round(part * 100)}%`).join(' ')
  return value === undefined ? undefined : String(value)
}

const facts: [name: string, label: string][] = [
  ['shortcut', 'Shortcut'],
  ['menu', 'Menu'],
  ['alias', 'Alias'],
]
// Drawn in the picture, so listed only where they changed.
const pictured: [name: string, label: string][] = [
  ['landscape', 'Landscape'],
  ['portrait', 'Portrait'],
  ['family', 'Family'],
]

/**
 * Every window action as the frame it produces, computed by the repository's own placeOn, on a landscape and a portrait
 * screen. The dashed frame in the relative families is where the sample window started.
 */
export function View(props: RendererProps) {
  const items = useItems(props)
  if (!items.length) return <EmptyDomain>The catalogue has no actions.</EmptyDomain>
  const groups = new Map<string, Item[]>()
  for (const item of items) {
    const family = String(item.entity.data?.family)
    groups.set(family, [...(groups.get(family) ?? []), item])
  }
  const rank = (family: string) => (families.includes(family) ? families.indexOf(family) : families.length)
  // Larger frames first, then row by row. After's frame places an item in every mode, so nothing moves.
  const place = (item: Item): Frame => frame((item.row.after ?? item.row.before)?.data?.landscape) ?? [0, 0, 0, 0]
  const area = ([, , w, h]: Frame) => Math.round(w * h * 100)
  const order = (a: Item, b: Item) => {
    const [first, second] = [place(a), place(b)]
    return (
      area(second) - area(first) || first[1] - second[1] || first[0] - second[0] || a.entity.label.localeCompare(b.entity.label)
    )
  }
  return (
    <ContentView>
      {[...groups]
        .sort(([a], [b]) => rank(a) - rank(b) || a.localeCompare(b))
        .map(([family, members]) => (
          <Group key={family} title={family}>
            <div
              style={{
                display: 'grid',
                gap: token.space(2),
                gridTemplateColumns: 'repeat(auto-fill, minmax(min(100%, 13rem), 1fr))',
              }}
            >
              {members.sort(order).map(item => {
                const listed = [
                  ...facts.filter(([name]) => item.entity.data?.[name] !== undefined || item.changed.has(name)),
                  ...pictured.filter(([name]) => item.changed.has(name)),
                ]
                return (
                  <EntityCard key={item.id} {...cardProps(item, props)} label={item.entity.label} titleFont="code">
                    <Screens item={item} last={!props.comparing && listed.length === 0} />
                    {listed.length > 0 && (
                      <Facts>
                        {listed.map(([name, label]) => {
                          const change = item.changed.get(name)
                          return (
                            <Fact key={name} label={label} font={name === 'alias' ? 'code' : 'text'}>
                              {change ? (
                                <ValueChange variant="text" before={text(change.before)} after={text(change.after)} />
                              ) : (
                                text(item.entity.data?.[name])
                              )}
                            </Fact>
                          )
                        })}
                      </Facts>
                    )}
                  </EntityCard>
                )
              })}
            </div>
          </Group>
        ))}
    </ContentView>
  )
}
