import { ChevronDown } from "lucide-react"
import { cn } from "@/lib/utils"

/** Marks a toolbar button that opens a menu. Buttons that toggle a panel show a pressed state instead. */
export function MenuChevron({ className }: { className?: string }) {
  return <ChevronDown aria-hidden="true" data-menu-chevron="" className={cn("-mr-1 text-muted-foreground", className)} />
}
