import {
  Bot,
  CloudUpload,
  Compass,
  Filter,
  FolderOpen,
  HardDrive,
  Home,
  Images,
  Inbox,
  Languages,
  Radio,
  Rss,
  ScrollText,
  Settings,
  Share2,
  Tv,
  UserRound,
  Users,
  Workflow,
  type LucideIcon,
} from "lucide-react";
import type { ServiceState } from "@/features/service/schema";
import { settingsScreens } from "@/features/settings/screens";
import { sourceScreens } from "@/features/sources/screens";
import { t } from "@/lib/i18n";

export interface NavItem {
  path: string;
  label: string;
  icon: LucideIcon;
  /** Something on this screen needs a look. */
  alert?: boolean;
  /** The tabs of this screen. The search lists them, the sidebar does not. */
  screens?: NavItem[];
}

export interface NavGroup {
  title: string;
  items: NavItem[];
}

const botNeedsLook = ({ connected, ok, admin, error }: ServiceState["bots"][number]) =>
  !connected || !ok || !admin || error !== "";

const storageItems = ({ bots, forum, sources, telegram }: ServiceState): NavItem[] => [
  { path: "/channel", label: t("Channel"), icon: Tv },
  { path: "/bots", label: t("Bots"), icon: Bot, alert: bots.some(botNeedsLook) },
  ...(sources && telegram.length > 0
    ? [{ path: "/sources", label: t("Sources"), icon: Rss, screens: sourceScreens() }]
    : []),
  { path: "/mirrors", label: t("Mirrors"), icon: Radio },
  {
    path: "/shared-library",
    label: t("Shared library"),
    icon: Share2,
    alert: forum != null && forum.error !== "",
  },
];

const automationItems = ({ local, pace, telegram }: ServiceState): NavItem[] => [
  { path: "/subtitles", label: t("Subtitles"), icon: Languages },
  { path: "/auto-filter", label: t("Auto-add filter"), icon: Filter },
  { path: "/rules", label: t("Rules"), icon: Workflow },
  { path: "/library-folders", label: t("Play from this computer"), icon: FolderOpen },
  ...(pace != null && telegram.length > 0
    ? [{ path: "/upload-pace", label: t("Upload pace"), icon: CloudUpload }]
    : []),
  ...(local ? [{ path: "/local-files", label: t("Local files"), icon: HardDrive }] : []),
];

/** The screens this service has, in the order of the sidebar. */
export const navigation = (state: ServiceState): NavGroup[] => [
  {
    title: t("General"),
    items: [
      { path: "/", label: t("Overview"), icon: Home },
      { path: "/requests", label: t("Requests"), icon: Inbox },
      { path: "/explore", label: t("Explore"), icon: Compass },
      { path: "/home-videos", label: t("Home videos"), icon: Images },
    ],
  },
  { title: t("Telegram storage"), items: storageItems(state) },
  { title: t("Media and automation"), items: automationItems(state) },
  {
    title: t("System"),
    items: [
      { path: "/users", label: t("Users"), icon: Users },
      {
        path: "/accounts",
        label: t("Accounts"),
        icon: UserRound,
        alert: state.telegram.length === 0,
      },
      { path: "/logs", label: t("Logs"), icon: ScrollText },
      { path: "/settings", label: t("Settings"), icon: Settings, screens: settingsScreens() },
    ],
  },
];
