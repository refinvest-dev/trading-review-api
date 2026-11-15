# ADR-082 요청 예산 측정·결정 대기 기록

작성일:2026-11-16. Go 기준 `56d487487b4714c88cd164902ee34298c0d74f8c`, Context 후보 `88431c7074c465c5946f2a00753f9583b6144739` / [PR](https://github.com/refinvest-dev/context/pull/78).
[예산 검토](../docs/design/workflow-request-budget-review.md)와 Context [정본 후보](https://github.com/refinvest-dev/context/blob/88431c7074c465c5946f2a00753f9583b6144739/docs/TRADING_REVIEW_REPROCESSING_REQUEST_BUDGET_REVIEW_DRAFT.md)를 함께 읽는다.

## 실제 수행

현재 DRAFT의 기존 resolver/validator로8개 예제와 두 synthetic terms 확장 payload를 구조 검증했다. compact UTF8/ASCII escape JSON byte·container depth·1MiB±1 byte/동일 object·최대 fit 개수 탐색을 수행했다.
VersionIdentifier의200자 제약을 확인했고, ASCII256자의 거절·86자/256UTF8 bytes 값의 구조 허용을 관측했다. checker/YAML·hash/vector는 수정하지 않았다.
정확 숫자/측정 정의는 Context 후보에 기록했다. synthetic target의 hash/registry/lineage는 검증하지 않았고 실제 caller inventory·bounded decoder·HTTP/메모리 수용으로 해석하지 않는다.
Context Markdown 회귀3개와 Analytics 정적 계약/문서 상대 링크417개를 통과했다. 전체 local No-Run checker는 재실행하지 않았다.
변경 relative link/anchor·fixed source·fence/공백·허용 범위·전체 Go 링크와 보호 파일20개의 hash를 검사하고 최종 집계/정확 head CI·전파 계획은 PR/로컬 기록으로 남긴다.

## 선행 상태와 보존

Context #77·Go #74는 병합됐다. 조사 중 외부에서 Core #141이 병합되고 local main이 `54892e23b3fca9d6e624176b17cc57ff40c01776`→`83a17e0ff3ecfc0971a0312dd582ff7412e3d2ff`로 이동했다.
agent는 Core merge/switch/reset을 수행하지 않았다. 기존 head의 ancestor·최신 remote main·clean 상태·PR merge SHA를 대조해 외부 변경으로 보존했다.
Core #141 head `7dfbd30422d03065a743785e5b62226fcc80ce9f`의 기존 CI 성공과 최신 Core/Context `bd2150941fda13940ad7f3d78188c2f48cf80ce0` 문서65개 sync 성공을 확인했다.
이후 작성한 candidate의 read-only plan은 아직 snapshot 적용 증거가 아니다. Context merge 후 최신 snapshot/marker·sync를 다시 확인한다.

## 미결/미실행

정책 채택 질문을 별도로 제시했으며 명시 답변 전까지 ADR-082는 DRAFT로 유지한다. 크기 측정의 경과 시간/문서 merge를 승인으로 해석하지 않는다.
구조/시각 수정안·저장 타입 기반 int32 제한 배제는 권고이며 정확 수치/전체 profile 적용은 별도 결정이다. ADR-080/081과 legacy/key/hash·원 receipt를 유지한다.
새 runtime/HTTP/codec·SQL/DDL/실험·부하/메모리·crypto/키 회전·실제 부재/backup restore·운영 inventory/E2E는 실행하지 않았다.
다음은 명시 채택 범위 기록과 정확한 ingress/profile/consumer·수치 검증의 구분이며 업무 구현/활성화는 별도다.
