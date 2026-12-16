// Pure visibility and navigation predicates for the shared Plan/Report web
// viewer shell and screens. Zero React or DOM dependencies so Node tests can
// verify every AI-OFF and AI-ON gating contract directly.
import type { Capabilities, CapabilitiesFeatures } from "../../client/types.ts";
import type { ScreenId } from "../routes.ts";
import { featureEnabled } from "./library-data.ts";

export interface NavItem {
  screen: ScreenId;
  path: string;
  label: string;
}

export interface SettingsHubItem {
  path: string;
  label: string;
  description: string;
  status?: string;
}

export interface SettingsNavLink {
  path: string;
  label: string;
}

export type ReaderContextTab = "evidence" | "notes" | "ask" | "links";

export function aiFeatureEnabled(features?: CapabilitiesFeatures): boolean {
  if (!features) return false;
  if (typeof features.ai === "boolean") return features.ai;
  return Boolean(features.provider || features.generation || features.questions || features.scans);
}

export function settingsAiStatusLabel(features?: CapabilitiesFeatures): "확인 중" | "켜짐" | "꺼짐" {
  if (features === undefined) return "확인 중";
  return aiFeatureEnabled(features) ? "켜짐" : "꺼짐";
}

export function primaryNavItems(features?: CapabilitiesFeatures): NavItem[] {
  const items: NavItem[] = [
    { screen: "home", path: "/", label: "홈" },
    { screen: "library", path: "/library", label: "서재" },
    { screen: "projects", path: "/projects", label: "프로젝트" },
  ];
  if (featureEnabled(features, "scans")) {
    items.push({ screen: "maintenance", path: "/maintenance", label: "정비" });
  }
  return items;
}

export function settingsHubItems(features?: CapabilitiesFeatures, host = false): SettingsHubItem[] {
  const items: SettingsHubItem[] = [
    {
      path: "/settings/backup",
      label: "백업 및 내보내기",
      description: "백업 상태 확인, 호스트 로컬 백업·검증·내보내기 안내",
    },
    {
      path: "/settings/storage",
      label: "저장 공간",
      description: "스테이징 용량 확인, 보관 업로드 이어하기 및 폐기",
    },
    {
      path: "/settings/projects",
      label: "프로젝트 및 소스",
      description: "프로젝트별 승인된 소스 경로와 보관 방식 관리",
    },
    {
      path: "/settings/sessions",
      label: "세션 및 보안 정책",
      description: "연결된 장치 관리, 세션 유휴·절대 만료 정책 설정",
    },
    {
      path: "/settings/retention",
      label: "보관 및 자동 삭제 정책",
      description: "휴지통·임시 데이터 보관 기간 및 자동 삭제 정책 설정",
    },
    {
      path: "/connect",
      label: "연결 및 장치",
      description: "현재 장치 연결 상태 확인, 새 장치 페어링 및 로그아웃",
    },
    {
      path: "/settings/ai",
      label: "AI 기능 설정",
      description: "AI 기능 켜기·끄기 및 제공자 준비 상태 확인",
      status: settingsAiStatusLabel(features),
    },
  ];
  if (featureEnabled(features, "scans")) {
    items.push({
      path: "/settings/maintenance",
      label: "정비 적용 정책",
      description: "정기 정비 일정, 점검 깊이, 작업 예산 및 자동 적용 정책 설정",
    });
  }
  return host ? items.filter(item => hostSettingsPath(item.path)) : items;
}

const hostSettingsPath = (path: string) => path !== "/connect" && path !== "/settings/sessions";

export function otherSettingsLinks(features?: CapabilitiesFeatures, excludePath?: string, host = false): SettingsNavLink[] {
  const scansEnabled = featureEnabled(features, "scans");
  const all: SettingsNavLink[] = [
    { path: "/settings", label: "설정 홈" },
    ...(scansEnabled ? [{ path: "/settings/maintenance", label: "정비 적용 정책" }] : []),
    { path: "/settings/retention", label: "보관 및 자동 삭제 정책" },
    { path: "/settings/sessions", label: "세션 및 보안 정책" },
    { path: "/settings/ai", label: "AI 기능 설정" },
    { path: "/connect", label: "연결 및 장치" },
    { path: "/settings/projects", label: "프로젝트 및 소스" },
    { path: "/settings/backup", label: "백업 및 내보내기" },
    { path: "/settings/storage", label: "저장 공간" },
  ];
  return all.filter(item => item.path !== excludePath && (!host || hostSettingsPath(item.path)));
}

export function libraryCapabilities(features?: CapabilitiesFeatures): {
  showGeneration: boolean;
  showDrafts: boolean;
  showFreshness: (hasFreshness: boolean) => boolean;
} {
  const showGeneration = featureEnabled(features, "generation");
  const showDrafts = featureEnabled(features, "drafts") || showGeneration;
  const scansEnabled = featureEnabled(features, "scans");
  return {
    showGeneration,
    showDrafts,
    showFreshness: (hasFreshness: boolean) => scansEnabled || hasFreshness,
  };
}

export function draftCapabilities(
  phase: string,
  scopeKind: string | undefined,
  features?: CapabilitiesFeatures,
): { canWrite: boolean; canRetryGeneration: boolean } {
  const ownerVerified = phase === "verified" && scopeKind === "owner";
  const generation = featureEnabled(features, "generation");
  const drafts = featureEnabled(features, "drafts");
  const canWrite = ownerVerified && (drafts || generation);
  return {
    canWrite,
    canRetryGeneration: canWrite && generation,
  };
}

export function readerContextTabs(
  features?: CapabilitiesFeatures,
  currentTab?: ReaderContextTab,
): ReaderContextTab[] {
  // Preserve mounted Ask tab on live capability withdrawal when already active.
  if (featureEnabled(features, "questions") || currentTab === "ask") {
    return ["evidence", "notes", "ask", "links"];
  }
  return ["evidence", "notes", "links"];
}

export function showManagementLinks(features?: CapabilitiesFeatures): boolean {
  return featureEnabled(features, "management_overlays");
}

export function showSourceAssessmentBlock(
  features: CapabilitiesFeatures | undefined,
  hasSavedAssessments: boolean,
): boolean {
  return featureEnabled(features, "scans") || hasSavedAssessments;
}

export function showVersionSemanticAssessment(features?: CapabilitiesFeatures): boolean {
  return featureEnabled(features, "scans");
}

export function showSourceProviderSettings(features?: CapabilitiesFeatures): boolean {
  return aiFeatureEnabled(features);
}

export function homeSectionGuidance(features?: CapabilitiesFeatures): string {
  return featureEnabled(features, "scans")
    ? "원본 변경과 의미 평가 상태는 근거 화면에서 별도로 확인하세요."
    : "원본 변경 여부는 근거 화면에서 별도로 확인하세요.";
}

export function isLoopbackOrigin(origin: string | null | undefined): boolean {
  if (!origin) return false;
  try {
    const url = new URL(origin);
    const host = url.hostname.toLowerCase();
    return host === "127.0.0.1" || host === "localhost" || host === "::1" || host === "[::1]";
  } catch {
    return false;
  }
}

/**
 * Pre-call guard enforcing the 4-environment Gul policy matrix:
 * - Haeryong local & Haeryong Tailscale allow Draft /rd/ preview.
 * - Gul local (loopback shellOrigin) allows Draft /rd/ preview.
 * - Gul remote (non-loopback hosted shellOrigin) disallows Draft /rd/ preview
 *   (`remote: false` in operation-manifest.json) and must NOT dispatch a doomed
 *   POST /api/v1/drafts/{id}/render-sessions call.
 */
export function draftPreviewPolicy(
  hostMode: boolean,
  publicOrigin: string | null | undefined,
  capabilities?: Pick<Capabilities, "features" | "renderer_unavailable_reason"> | null,
): { allowed: boolean; reason: string | null } {
  if (capabilities?.features?.drafts === false || capabilities?.features?.draft_preview === false) {
    return { allowed: false, reason: "feature_not_ready" };
  }
  if (hostMode) {
    if (capabilities?.renderer_unavailable_reason) {
      return { allowed: false, reason: capabilities.renderer_unavailable_reason };
    }
    const effectiveOrigin = publicOrigin ?? (typeof location !== "undefined" ? location.origin : null);
    if (effectiveOrigin && !isLoopbackOrigin(effectiveOrigin)) {
      return { allowed: false, reason: "remote_draft_preview_disallowed" };
    }
  }
  return { allowed: true, reason: null };
}
