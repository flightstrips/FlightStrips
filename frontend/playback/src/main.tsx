import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import "./index.css"
import App from "./App"
import { Toaster } from "@/components/ui/sonner"
import { TooltipProvider } from "@/components/ui/tooltip"
import { initAnalytics } from "@/lib/analytics"
import { RecordingAuthProvider } from "@/server-recordings/auth"

initAnalytics()

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <TooltipProvider delayDuration={300}>
      <RecordingAuthProvider><App /></RecordingAuthProvider>
      <Toaster theme="dark" position="bottom-right" offset={{ bottom: 96, right: 16 }} />
    </TooltipProvider>
  </StrictMode>,
)
