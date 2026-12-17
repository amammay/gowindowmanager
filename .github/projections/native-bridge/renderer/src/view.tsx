import {Fragment} from 'react'
import {tableSortControls} from '@githubnext/projections-sdk/kit'
import {ContentView, DataTable, EmptyDomain, Identifier, useTableProps} from '@githubnext/projections-sdk/kit/react'
import type {Entity} from '@githubnext/projections-sdk/kit'
import type {RendererProps, ViewOptions} from '@githubnext/projections-sdk/kit/react'

const field = (entity: Entity, name: string) => String(entity.data?.[name] ?? '')

const columns = [
  {id: 'function', label: 'C function', value: (entity: Entity) => entity.label, font: 'code' as const},
  {
    id: 'go',
    label: 'Go side',
    value: (entity: Entity) => field(entity, 'go'),
    // Each name unbroken; the lines break between them.
    // Padded, so a cell of several lines keeps its text inside a changed row's region.
    render: (entity: Entity) => (
      <span style={{display: 'block', paddingBlock: 2}}>
        {field(entity, 'go')
          .split(', ')
          .map((name, index, names) => (
            <Fragment key={name}>
              <Identifier truncate>{index < names.length - 1 ? `${name},` : name}</Identifier>{' '}
            </Fragment>
          ))}
      </span>
    ),
    // Sized to its longest name, so an unbroken one never reaches the next column.
    width: 'fit' as const,
    font: 'code' as const,
  },
  {id: 'apis', label: 'macOS APIs', value: (entity: Entity) => field(entity, 'apis'), wrap: true},
]

export const options: ViewOptions = {
  controls: tableSortControls({columns}),
  nouns: {
    function: {singular: 'Go to C function', plural: 'Go to C functions'},
    callback: {singular: 'C to Go callback', plural: 'C to Go callbacks'},
  },
}

/** Every crossing of the cgo boundary, under the file that implements it, with the macOS APIs it reaches. */
export function View(props: RendererProps) {
  const table = useTableProps(props)
  const rows = props.model.entities
  if (!rows.length) return <EmptyDomain>Nothing crosses between Go and Objective-C.</EmptyDomain>
  const file = (row: (typeof rows)[number]) => field((row.after ?? row.before)!, 'file')
  const ordered = [...rows].sort((a, b) => {
    const [first, second] = [file(a), file(b)]
    // Callbacks, defined in Go, after the functions defined in Objective-C.
    return Number(first.endsWith('.go')) - Number(second.endsWith('.go')) || first.localeCompare(second) || a.id.localeCompare(b.id)
  })
  return (
    <ContentView>
      <DataTable
        {...table}
        label="Functions that cross between Go and Objective-C"
        noun="functions"
        columns={columns}
        rows={ordered}
        group={row => ({key: file(row), label: <Identifier>{file(row)}</Identifier>})}
      />
    </ContentView>
  )
}
