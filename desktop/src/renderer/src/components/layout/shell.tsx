import { useEffect, useRef, useState } from "react";
import { Outlet, useLocation } from "react-router";
import { SidebarInset, SidebarProvider } from "@/components/ui/sidebar";
import { Banners } from "@/features/service/banners";
import type { ServiceState } from "@/features/service/schema";
import { AppSidebar } from "./app-sidebar";
import { GoToScreen } from "./go-to-screen";
import { Header } from "./header";
import { navigation } from "./navigation";

interface ShellProps {
  state: ServiceState;
  serviceVersion: string;
}

/**
 * The frame around every screen of a running service. The header spans the window as its title bar,
 * and only the screen below it scrolls, so the window buttons never cover a scroll bar.
 */
export const Shell = ({ state, serviceVersion }: ShellProps) => {
  const [searching, setSearching] = useState(false);
  const groups = navigation(state);
  const { pathname } = useLocation();
  const screen = useRef<HTMLDivElement>(null);
  // Another screen starts at its top. The window does not scroll, so nothing else resets it.
  useEffect(() => {
    if (screen.current) {
      screen.current.scrollTop = 0;
    }
  }, [pathname]);
  return (
    <SidebarProvider className="h-svh flex-col">
      <Header
        onSearch={() => {
          setSearching(true);
        }}
      />
      <div className="flex min-h-0 flex-1">
        <AppSidebar groups={groups} version={serviceVersion} />
        <SidebarInset ref={screen} className="min-w-0 overflow-y-auto">
          <main className="space-y-4 p-4">
            <Banners state={state} serviceVersion={serviceVersion} />
            <Outlet context={state} />
          </main>
        </SidebarInset>
      </div>
      <GoToScreen groups={groups} open={searching} onOpenChange={setSearching} />
    </SidebarProvider>
  );
};
