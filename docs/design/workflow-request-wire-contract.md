# 재처리 endpoint profile·오류·Core 중계 적용

상태: **계약 상세 설계 확정·Go runtime 적용 전**, 2026-11-16. Context `ab25bb42d51218c43787d53cfd96a7e28d19a520`의 [wire 계약](https://github.com/refinvest-dev/context/blob/ab25bb42d51218c43787d53cfd96a7e28d19a520/docs/TRADING_REVIEW_REPROCESSING_WIRE_CONTRACT.md)·[consumer 수용 계획](https://github.com/refinvest-dev/context/blob/ab25bb42d51218c43787d53cfd96a7e28d19a520/docs/TRADING_REVIEW_REPROCESSING_CONSUMER_ACCEPTANCE.md)을 고정 참조한다.
기존 [ADR-082 정책 연결](workflow-request-profile.md)·ADR-080/081을 유지한다. public/internal YAML은 DRAFT이고 issuer/Member 권위·나머지 Workflow/child/private 계약을 이번 설계로 채택하지 않는다.

## 고정 mapping과 DTO 경계

public POST `/trading-review/v2/trading-books/{tradingBookId}/reprocessing-runs`와 internal POST `/internal/trading-review/v1/trading-books/{tradingBookId}/reprocessing-runs`는
`trading-reprocessing-admission-v1`에 고정된다. client profile selector를 받지 않고 서버가 원 descriptor/decision에 profile을 기록한다.
namespace는 `requestTradingReprocessing`이며 Book/API/profile로 분할하지 않는다. profile 이름을 logical SHA root/Compute child hash에 추가하지 않는다.
input profile·저장 codec/crypto epoch·서비스 인증/위임·기술 profile lock row를 혼동하지 않는다. 원 profile을 최신 값으로 보정해 key를 재결속하지 않는다.

Core는 인증/CSRF·미디어/encoding/상한 확인 뒤 최대1MiB 원 JSON bytes와 단일 원 key를 전달한다. DTO/map 재직렬화·default/trim/시각 보정·압축 해제·hidden POST retry를 하지 않는다.
Go inbound가 strict req DTO를 만든 뒤 typed Command/Result로 변환한다. Domain이 HTTP/raw JSON/SQL/현재 clock을 알지 않는 경계를 유지한다.
bounded buffer는 허용되지만 전체 동시 요청/메모리·취소/불완전 수신을 제한/검증한다. request/header/body dump를 로깅에 추가하지 않는다.
원문 보존은 hop의 요청 body 규칙이다. 동일 key 비교는 raw byte hash가 아니라 기존 profile별 descriptor/presence 의미다. 원 HTTP body의 영구 저장을 강제하지 않는다.

## Schema와 과거 자료 분리

Context [public YAML](https://github.com/refinvest-dev/context/blob/ab25bb42d51218c43787d53cfd96a7e28d19a520/openapi/drafts/trading-review-reprocessing-public.yaml)의 Request*는 신규 접수 전용 closed schema다.
body/UTF8 bytes·depth·동적 map key·정수 token 제약은 명시 vendor extension과 정적 checker로 연결했고, 표준 maxLength로 byte 한도를 대체하지 않는다.
strict integer token은 신규 Request*에만 적용한다. 기존 View/Target/opaque ID·과거 receipt에 신규 시각/byte 규칙을 소급하지 않는다.
원 Config·표기·full Target/출력/parent·원 pin/hash·원 admission을 보존한다. source/저장 Restore 이상을 malformed request/No-Run으로 바꾸지 않는다.

## 오류의 소유자와 mapper

| 경계 | 확정 의미 |
|---|---|
| Go 접수 inbound |400 INVALID_REQUEST·413 REQUEST_BODY_TOO_LARGE·415 UNSUPPORTED_CONTENT_ENCODING/UNSUPPORTED_MEDIA_TYPE. 이 거절로 새 Run/admission receipt 없음 |
| Go application | 기존 current authority/Guard·409 conflict·기록410/422·No-Run·503 UNKNOWN/의존 장애. 같은 실제 Tx/원 fence·commit 확인 유지 |
| Core/Gateway public relay |502 UPSTREAM_RESPONSE_INVALID(false)·504 UPSTREAM_TIMEOUT(true). internal Go registry에 이 두 오류를 넣지 않음 |
| 내부 service/위임 실패 | Core가 browser 로그인401로 번역하지 않고500 INTERNAL_ERROR(false). 정상 current-user/owner/Guard 거절은 기존403/404/410 의미 보존 |
| Web | code로 분기·현재 trace와 제한 재시도. 원 key/body 유지·502/false도 이전 접수 부재/rollback 증거가 아님 |

retryable은 동일 요청 자동 재시도 권고다. 새 key/실패 Run 업무 retry·취소와 구분한다. domain/application에 public relay HTTP code를 끌어들이지 않는다.
error details는 허용 정적 field/reason만, 일반 오류에 Run ID를 추가하지 않는다. 현재 trace·no-store/Vary·선택 유효 Retry-After는 inbound/relay가 구성한다.
인증→path/key/query→media/encoding→bounded JSON→현재 소유권/Guard→원 receipt/새 admission의 계약 순서를 지킨다. 공통 transport 제한은 별도이며 오류 수집 때문에 무제한 drain하지 않는다.
취소는 기존 body 없는 operation/원 cancel namespace이고 browser abort·timeout·JWT 만료를 작업 취소로 연결하지 않는다.

## 소비자별 실제 검증 경계

- Core: 두 hop body/key 보존·미디어/압축/중복 header·APM/filter·정상 JWT/CSRF와 service+위임·정확 public 오류 mapper/응답 부분 전송 실패.
- Go: req→Command/Result·New/Restore 오류 구분·bounded decoder/메모리·현재 owner/Guard·same-key/original receipt/UNKNOWN·원자 Tx.
- Web: runtime 오류 union/nullable/ID·인증 refresh와 내부 인증 실패 구분·같은 요청 제한 재시도·abort/cancel 분리.
- Compute adapter: 승인 child projection과 Config/hash/inputIdentity/fingerprint 전체 왕복. 원 parent 전체를 child DTO로 보내거나 일부 hash를 임의 재작성하지 않음.

Context 정적 검사는8operations/168examples/275schema cases·68profile boundaries·38rejected mutations를 통과했다. byte/depth probe는 synthetic 정적 검사이며 실제 HTTP/heap/Core relay 증거가 아니다.
새 Go Store/Use Case/API/Worker·Core 중계·Web decoder·SQL/DDL·hash oracle/Compute 실행·부하/E2E는 이번 범위에 없다.
기존 WR-DRAFT/WF/WUC/TR-ACC에 연결하고 [검토 기록](../../engineering/WORKFLOW_REQUEST_WIRE_CONTRACT_REVIEW.md)·[현재 준비도](../../engineering/DESIGN_READINESS.md)에서 설계 확정과 실제 미실행을 구분한다.
