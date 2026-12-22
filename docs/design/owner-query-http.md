# Owner Query HTTP 경계

상태: ADR-086의 두 metadata GET을 명시 Handler로 준비하는 구현 설계(2026-11-24).
[인증 capability](owner-query-admission.md)에 HTTP 변환을 연결한다. Main mount/Core proxy·실제 secret/DB 인계·운영 활성화는 별도다.
정본은 [Context 정책](https://github.com/refinvest-dev/context/blob/8f00652381ef3c81b9fd11b7e4e452c8f98c451c/docs/TRADING_REVIEW_OWNER_QUERY_AUTH_POLICY.md)과
연결된 미활성 Owner Query OpenAPI·현재 Core TradingAccount/TradingBook/ErrorResponse다. YAML의 draft/runtime-disabled는 유지한다.

## 책임과 순서

`ownerread/internal/adapter/http/ownerquery`가 두 exact path만 처리한다. 기본 ServeMux의 redirect/HEAD fallback을
사용하지 않는다. unsupported method/route는 metadata를 실행하지 않고 404로 거절한다. HEAD는 body도 반환하지 않는다.
모듈 root → 자기 composition → HTTP adapter + 기존 delegation gate + Core authority + query를 연결한다.
bootstrap은 pool/Runner를 빌려 조립한 Handler와 owner-managed close만 반환한다.

기본 Transport framing/TLS·상한 → 인증 header 추출 → service/JWT/caller → Core authority →
HTTP path/GET 입력 검증 → 기존 query/현재 Guard → 명시 DTO 또는 안전 오류 순서다.
인증 전 입력 오류로 resource 존재/값을 유출하지 않는다. delegation gate에는 **내부 소비자용 ID decoder 함수**를
연결해 인증 이후에만 입력을 검증한다. HTTP 객체/decoder를 기존 공개 Request나 Application에 넣지 않는다.
기존 in-process Account/Book capability도 같은 검증/권위 경로를 유지한다. decoder는 동기·순수·bounded여야 한다.

## HTTP 지원과 예산

- 현재 명시 Handler는 handshake가 끝난 TLS1.2 이상만 지원한다. Forwarded/X-Forwarded-Proto를 TLS 증명으로 쓰지 않는다.
  신뢰 termination 뒤 평문 연결은 이번 지원 범위가 아니며 별도 검증된 boundary가 필요하다.
- aggregate header는 name/value 포함 16 KiB, request target은 256 bytes, Authorization은 135 bytes,
  delegation은 4096 bytes로 제한한다. 이는 초기 구현 예산이며 제품 JWT 상한을 완화하지 않는다.
  실제 listener의 read-header/connection 제한은 별도이며 거대한 raw header가 Handler까지 오기 전에 적용해야 한다.
- 인증 header는 case-insensitive 이름 전체에서 정확히 하나만 허용한다. 병합 comma·빈 값·공백/제어 문자는 거절한다.
  Bearer scheme은 case-insensitive, separator는 단일 ASCII space, credential은 기존 gate 규칙을 따른다.
- ID는 canonical positive decimal int64이며 query/fragment·encoded path·추가 slash를 받지 않는다.
  GET body/transfer encoding/content encoding/trailer는 받지 않는다. body를 읽으며 대기하지 않고 HTTP/1에서는
  connection close로 후속 drain을 피한다. 지원하지 않는 GET 입력은 인증/authority 후 400이다.
- request local timeout은 Handler 진입부터 적용하고 admission의 child timeout은 그 남은 budget 안에서 동작한다.
  parent cancel은 조회 Context만 취소하며 응답 쓰기를 중단한다. deadline은 504이며 durable 작업 취소가 아니다.

## DTO와 오류

Account는 id/venue/displayName/status/createdAt만, Book은 id/tradingAccountId/venue/productFamily/
positionMode/settlementAsset/reviewTimezone/status/createdAt만 명시 변환한다. ID는 문자열, 시각은 UTC다.
Book displayName·owner/generation·내부 field를 노출하거나 모르는 optional latest pointer를 만들지 않는다.
JSON은 먼저 bounded buffer에 직렬화한 뒤 status/body를 쓰며 부분 결과/직렬화 오류를 성공으로 내보내지 않는다.

모든 처리 응답은 no-store·JSON·nosniff이며 새로운 trace response header/challenge/redirect는 없다.
오류는 code/message/traceId/retryable 네 필드만 쓴다. message는 OpenAPI 예제의 안전한 영어 문구로 고정한다.
SERVICE_AUTHENTICATION_FAILED/USER_DELEGATION_INVALID 401, CALLER_NOT_ALLOWED/MEMBER_ACCESS_DENIED 403,
INVALID_REQUEST 400, RESOURCE_NOT_FOUND 404, RESOURCE_DELETED 410, AUTHORITY_UNAVAILABLE/
OWNER_QUERY_UNAVAILABLE 503(retryable), REQUEST_DEADLINE_EXCEEDED 504(retryable)다.
알 수 없는 오류는 OWNER_QUERY_UNAVAILABLE로 축약하고 원인/입력/metadata를 직렬화하지 않는다.
Core의 내부401/서비스403→공개502 mapping은 다음 Core proxy PR에서 구현한다.

## Trace 기술 경계

W3C parsing/propagation은 [OpenTelemetry Go v1.47.0](https://github.com/open-telemetry/opentelemetry-go/releases/tag/v1.47.0)의
[TraceContext](https://pkg.go.dev/go.opentelemetry.io/otel@v1.47.0/propagation)를 사용한다. SDK/exporter·전역 provider는 등록하지 않는다.
`platform/tracecontext`는 단일 parent/최대512 bytes, state 최대512 bytes/32 members를 제한하고
공식 parser로 검사한다. 중복/잘못된 parent는 새 random trace로 시작하며 state도 버린다.
같은 header key의 여러 state는 bounded join 후 검사하고 case-variant key ambiguity는 버린다.
유효 parent 없는 state와 baggage는 전달하지 않는다. 자체 user/credential/token attribute를 추가하지 않는다.

Handler와 authority outbound에는 각각 새 random span ID를 만들고 같은 trace ID로 연결한다.
이는 wire context/correlation 구현이며 span 저장/수집·관측 시스템이나 sampling/부하 수용 완료가 아니다.
오류 traceId는 현재 요청의 32-hex trace ID다. 이미 Context에 있던 미검증 parent를 inbound header 대신 신뢰하지 않는다.

## 검증 범위

HTTP framing/header/auth 우선순위·두 DTO/error registry·trace/cancel·closed Handler와 실제 TLS request를 검사한다.
Kotlin 고정 token → Go TLS HTTP → Core TLS contract fixture → 실제 PostgreSQL owner/parent/tombstone까지 연결한다.
실제 Core network/Member DB가 아닌 contract fixture임을 구분한다. Core browser proxy/HS256/CSRF,
실제 키/회원 초기화·migration/history/단일 writer·backup restore, callback 부하와 Main 활성화는 후속이다.
