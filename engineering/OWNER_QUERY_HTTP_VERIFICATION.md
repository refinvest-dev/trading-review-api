# 두 Owner Query HTTP Handler 구현 검증

기준일: 2026-11-24. [ADR-086 적용/지원 예산](../docs/design/owner-query-http.md)에 따라 두 metadata GET을
명시 Handler로 준비했다. Main의 health-only API와 Core의 기존 browser route는 바꾸지 않았다.
준비 capability와 운영 활성화는 다르며 Context OpenAPI의 draft/runtime-disabled도 유지한다.

## 코드와 검토 결과

[bootstrap.NewOwnerQueryHTTP](../internal/bootstrap/owner_admission.go) →
[모듈 root](../internal/modules/tradingrecord/owner_admission.go) → 자기 composition에서 기존 인증 gate와
[HTTP adapter](../internal/modules/tradingrecord/ownerread/internal/adapter/http/ownerquery/handler.go)를 연결한다.
HTTP 타입은 조립/adapter에만 있고 Domain/Application/모듈 간 업무 contract에는 없다.
기존 ingress Request의 raw 자격과 업무 contract 금지 규칙의 범위도 적용 지도에서 구분했다.

- TLS1.2 이상·aggregate header/request-target 예산과 중복/병합 자격 header를 검사한다.
- 입력 decoder는 service/JWT/caller/Core authority 이후, 기존 DB query 전에 호출한다.
  잘못된 JWT+잘못된 path/query는 인증 오류이며 잘못된 GET 입력은 resource query를 시작하지 않는다.
- metadata DTO는 현재 Core field만 변환한다. ID는 string, 시각은 UTC이며 Book displayName/owner/generation·미확인 latest pointer는 내보내지 않는다.
- 오류 registry의 status/code/message/retryable·현재 traceId와 no-store를 명시 변환한다.
  partial view/raw cause는 버리고, 직렬화/UTF8/16 KiB 예산 이상은 안전한 unavailable로 처리한다.
- [tracecontext](../internal/platform/tracecontext/context.go)는 OpenTelemetry API v1.47.0의 W3C parser를 사용한다.
  검증된 parent/state만 전파하고 Handler/authority에 새 span ID를 만든다. baggage나 새 사용자/토큰 attribute를 추가하지 않는다.
  SDK/exporter·전역 provider는 등록하지 않았다. 이것을 span 수집/실제 관측 운영 성공으로 해석하지 않는다.
- cancel은 read/RPC Context를 취소하고 응답 쓰기를 중단한다. deadline은 504이며 durable job 취소는 아니다.
  owner는 HTTP 요청 drain/join 후 close, 마지막에 borrowed pool을 종료한다.

## 실제 검사

Go 1.27.3/Windows, loopback refinvest_integration의 disposable schema를 사용했다.
표적 197 pass/0 fail/0 skip, 전체 직렬 1653 pass/2 fail/0 skip. 수는 부모 subtest/fuzz seed를 포함한다.
format/tidy·API/Worker build·전체 vet는 통과했다.
전체 직렬 회귀의 기존 bootstrap `canceled-after-bind`가 listener 준비 단계에서 `runtime listen failed`로 실패했다(부모 포함 2 fail).
새 HTTP/인증 경로는 통과했다. 실패한 기존 시나리오만 재확인한 결과는 부모 포함 2 pass/0 fail이었다.
이 실패를 전체 로컬 성공으로 표시하지 않으며 정확 head Linux race/필수 PostgreSQL CI와 별도로 구분한다.

| 경로 | 실제 확인 |
|---|---|
| HTTP 단위 | 두 DTO/UTC/bigint·오류 registry·duplicate/case/size/TLS·body 무독해·HEAD/잘못된 route·deadline/cancel·직렬화/UTF8/예산 |
| trace | 잘못된/중복 parent는 새 trace, 잘못된/과대/부모 없는 state 제거, 여러 state bounded join·outbound child·baggage 제거·Context 취소 |
| gate | 기존 in-process/Kotlin 18 vector 회귀, authority→decoder→query 순서·입력/권위 실패 시 query 차단 |
| 실제 TLS+PostgreSQL | Kotlin 고정 token→Go HTTPS Handler→Core HTTPS contract fixture→실제 owner/parent/foreign/삭제/tombstone/닫힌 Handler |
| 브라우저 abort 모사 | 실제 Go TLS client 취소→Core RPC Context 취소→Handler join, business query 0회 |
| 경계/보존 | architecture test, 변경 문서 링크/anchor/고정 source·diff·기존 환경/사용자 파일 보존 검사 |

첫 표적 검사에서 test fixture SQL의 문장 구분자 누락을 발견해 수정했다. 실패를 성공으로 계산하지 않고 재검사 결과를 위에 기록했다.
Go listener/timeout 수치가 운영 SLO로 확정됐다는 뜻은 아니다. production secret을 만들거나 환경 파일을 수정하지 않았다.

## 남은 경계와 다음 PR

Core server는 contract fixture다. Core #149의 실제 Member DB/MVC 증거와 이번 Go TLS/DB 증거를 합쳐 실제
Core→Go→Core service E2E 성공으로 해석하지 않는다. Core signing issuer를 이번에 새로 생산 실행하지도 않았다.

다음은 **Core의 명시 owner-query HTTP client/proxy와 두 browser GET 연결 준비**다. 인증된 principal에서 위임을
발급하고 외부 내부자격/identity header를 제거·재구성하며, 내부401/서비스403→공개502 등 ADR-086 오류 mapping을 적용한다.
기존 browser HS256/CSRF·정확 body/status 처리·trace와 timeout/abort·callback pool/Tx 비보유를 함께 검증해야 한다.

현재 Go Handler는 direct TLS만 지원한다. trusted TLS termination·실제 키/credential/회원 초기화·DDL/history/ID·
Core TR 단일 writer/backup restore·callback 부하·실제 service E2E와 ADR-0007 Main/readiness 활성화는 후속이다.
HTTP Context에 들어온 deadline은 보존하지만 cross-service absolute deadline header 계약을 새로 만들지 않았다.
두 GET 외의 목록/쓰기/Import/Worker 권한으로 확대하지 않는다.
