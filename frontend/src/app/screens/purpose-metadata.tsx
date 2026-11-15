import type { DocumentPurpose } from "../../client/types.ts";

export const PURPOSE_LABELS: Record<DocumentPurpose,string> = {
 plan:"계획", result_report:"결과 보고", decision_request:"결정 요청", investigation:"조사", explanation:"설명",
};
export function PurposeOptions() {
 return <>{Object.entries(PURPOSE_LABELS).map(([value,label])=><option key={value} value={value}>{label}</option>)}</>;
}
export function purposeLabel(purpose:DocumentPurpose|undefined):string {
 return purpose ? PURPOSE_LABELS[purpose] : "미분류";
}
export function PurposeMetadata({purpose,snapshot,currentProject,projectId,known=true}:{purpose?:DocumentPurpose;snapshot?:string;currentProject?:string;projectId?:string;known?:boolean}) {
 return <dl className="draft-target purpose-metadata" aria-label="문서 목적과 프로젝트 기록">
  <dt>문서 목적</dt><dd>{known?purposeLabel(purpose):"읽을 수 있는 발행 버전 없음"}</dd>
  <dt>생성 당시 프로젝트 이름</dt><dd>{known?(snapshot??"기록 없음"):"확인 불가"}</dd>
  <dt>현재 프로젝트</dt><dd>{currentProject??"이름 확인 불가"}{projectId?` · ${projectId}`:""}</dd>
 </dl>;
}
