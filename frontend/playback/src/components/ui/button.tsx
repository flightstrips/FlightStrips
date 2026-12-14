import * as React from "react"
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "cn"
import { Slot } from "radix-ui"

// Control Center look: controls are pills. `default` is the ink pill (one per screen), `outline` the secondary.
// Heights stay compact (24 to 32 px) because this is a dense tool; `lg` is the framework's 40 px.
const buttonVariants = cva(
  "group/button inline-flex shrink-0 items-center justify-center rounded-full border border-transparent bg-clip-padding text-[13px] font-medium whitespace-nowrap transition-[color,background-color,border-color,opacity] duration-150 select-none disabled:pointer-events-none aria-invalid:border-destructive [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
  {
    variants: {
      variant: {
        default:
          "bg-primary text-primary-foreground hover:opacity-[0.88] disabled:bg-chip disabled:text-ink-off",
        outline:
          "border-border bg-card text-foreground hover:bg-accent active:bg-chip aria-expanded:bg-accent disabled:text-ink-off",
        secondary:
          "bg-secondary text-secondary-foreground hover:bg-chip active:bg-line-strong aria-expanded:bg-chip disabled:text-ink-off",
        ghost:
          "text-ink-2 hover:bg-accent hover:text-foreground active:bg-chip aria-expanded:bg-accent aria-expanded:text-foreground disabled:text-ink-off",
        soft: "bg-brand-soft text-brand-ink hover:opacity-[0.88] disabled:bg-transparent disabled:text-ink-off",
        destructive:
          "bg-danger-soft text-destructive hover:opacity-[0.88] disabled:bg-transparent disabled:text-ink-off",
        link: "text-brand-ink underline-offset-4 hover:underline disabled:text-ink-off",
      },
      size: {
        default:
          "h-8 gap-1.5 px-3.5 has-data-[icon=inline-end]:pr-2.5 has-data-[icon=inline-start]:pl-2.5",
        xs: "h-6 gap-1 px-2.5 text-xs has-data-[icon=inline-end]:pr-1.5 has-data-[icon=inline-start]:pl-1.5 [&_svg:not([class*='size-'])]:size-3",
        sm: "h-7 gap-1 px-3 text-[12.5px] has-data-[icon=inline-end]:pr-2 has-data-[icon=inline-start]:pl-2 [&_svg:not([class*='size-'])]:size-3.5",
        lg: "h-10 gap-2 px-4 text-[13.5px] has-data-[icon=inline-end]:pr-3 has-data-[icon=inline-start]:pl-3",
        icon: "size-8",
        "icon-xs": "size-6 [&_svg:not([class*='size-'])]:size-3",
        "icon-sm": "size-7",
        "icon-lg": "size-10",
      },
    },
    compoundVariants: [
      // An icon button without a fill is a rounded square (radius 8), as in the framework's row actions.
      { variant: "ghost", size: ["icon", "icon-sm", "icon-lg"], className: "rounded-md" },
      { variant: "ghost", size: "icon-xs", className: "rounded-sm" },
    ],
    defaultVariants: {
      variant: "default",
      size: "default",
    },
  }
)

function Button({
  className,
  variant = "default",
  size = "default",
  asChild = false,
  ...props
}: React.ComponentProps<"button"> &
  VariantProps<typeof buttonVariants> & {
    asChild?: boolean
  }) {
  const Comp = asChild ? Slot.Root : "button"

  return (
    <Comp
      data-slot="button"
      data-variant={variant}
      data-size={size}
      className={cn(buttonVariants({ variant, size, className }))}
      {...props}
    />
  )
}

export { Button, buttonVariants }
