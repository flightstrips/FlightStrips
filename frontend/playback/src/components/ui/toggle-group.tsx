import * as React from "react"
import { cn } from "cn"
import { ToggleGroup as ToggleGroupPrimitive } from "radix-ui"

type GroupSize = "default" | "sm" | "lg"

const ToggleGroupContext = React.createContext<{ size: GroupSize }>({ size: "default" })

// A toggle group is the segmented control: a track pill with 3 px padding, the selected segment lifted off it.
function ToggleGroup({
  className,
  size = "default",
  orientation = "horizontal",
  children,
  ...props
}: React.ComponentProps<typeof ToggleGroupPrimitive.Root> & {
  size?: GroupSize
  orientation?: "horizontal" | "vertical"
}) {
  return (
    <ToggleGroupPrimitive.Root
      data-slot="toggle-group"
      data-size={size}
      data-orientation={orientation}
      className={cn(
        "group/toggle-group flex w-fit flex-row items-center gap-0.5 rounded-full bg-track p-[3px] data-[size=default]:h-8 data-[size=lg]:h-9 data-[size=sm]:h-7 data-vertical:h-auto data-vertical:flex-col data-vertical:items-stretch data-vertical:rounded-xl",
        className
      )}
      {...props}
    >
      <ToggleGroupContext.Provider value={{ size }}>{children}</ToggleGroupContext.Provider>
    </ToggleGroupPrimitive.Root>
  )
}

function ToggleGroupItem({
  className,
  children,
  ...props
}: React.ComponentProps<typeof ToggleGroupPrimitive.Item>) {
  const { size } = React.useContext(ToggleGroupContext)

  return (
    <ToggleGroupPrimitive.Item
      data-slot="toggle-group-item"
      data-size={size}
      className={cn(
        "inline-flex h-full min-w-7 shrink-0 items-center justify-center gap-1 rounded-full px-3 text-[13px] font-[450] whitespace-nowrap text-ink-2 transition-colors duration-150 hover:text-foreground disabled:pointer-events-none disabled:text-ink-off data-[size=sm]:px-2.5 data-[size=sm]:text-[12.5px] data-[state=on]:bg-segment data-[state=on]:font-medium data-[state=on]:text-foreground data-[state=on]:shadow-lift group-data-vertical/toggle-group:h-7 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
        className
      )}
      {...props}
    >
      {children}
    </ToggleGroupPrimitive.Item>
  )
}

export { ToggleGroup, ToggleGroupItem }
