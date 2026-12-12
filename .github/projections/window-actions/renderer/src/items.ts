import {useMemo} from 'react'
import {createStagedTimeline, current, diffModel, isChanged} from '@githubnext/projections-sdk/kit'
import type {ChangeClassification, Entity, FieldChange} from '@githubnext/projections-sdk/kit'
import type {RendererProps} from '@githubnext/projections-sdk/kit/react'

/** One entity as a view draws it in any mode: the version to show and how its change is marked. */
export interface Item {
  id: string
  entity: Entity
  row: RendererProps['model']['entities'][number]
  /** Diff mode's change; undefined in the progress modes, which mark by emphasis. */
  mark: ChangeClassification | undefined
  emphasis: number
  presence: number
  /** Diff mode's changed `data` fields, by name. */
  changed: Map<string, FieldChange>
}

/** Every entity of the model: the union of both revisions in the diff, else the version the progress has reached. */
export function useItems(props: RendererProps): Item[] {
  const {model, schedule, progress, diff} = props
  const union = useMemo(() => (diff ? diffModel(model) : undefined), [diff, model])
  const timeline = useMemo(() => createStagedTimeline(model, schedule), [model, schedule])
  if (union) {
    return union.entities.map(item => ({
      id: item.id,
      entity: item.entity,
      row: item.row,
      mark: item.change,
      emphasis: isChanged(item.row) ? props.emphasis(item.row) : 0,
      presence: 1,
      changed: new Map(item.fields.filter(field => field.source === 'data').map(field => [field.key, field])),
    }))
  }
  return model.entities.map(row => ({
    id: row.id,
    entity: current(row, timeline.local(row.id, progress)),
    row,
    mark: undefined,
    emphasis: isChanged(row) ? props.emphasis(row) : 0,
    presence: timeline.presence(row.id, progress),
    changed: new Map(),
  }))
}

/** The props an `EntityCard` takes from an item. */
export function cardProps(item: Item, props: RendererProps) {
  return {
    id: item.id,
    selected: props.selectedId === item.id,
    onSelect: props.onSelect,
    change: item.row,
    emphasis: item.emphasis,
    presence: item.presence,
    ...(item.mark ? {mark: item.mark} : {}),
  }
}
