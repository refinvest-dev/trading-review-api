# Account 목록 wire·consumer 적용

기준일:2026-11-28. [Context wire/consumer 정본](https://github.com/refinvest-dev/context/blob/04a5b3d7aacb4ed8117eb75b051eb1c76c9823d4/docs/TRADING_REVIEW_ACCOUNT_LIST_WIRE_CONTRACT.md)을 고정해 읽는다.
ADR-087은 채택됐으며 public/internal schema·정적 reference는 반영했다. Go의 목록 ingress/profile/HTTP는 [명시 capability](../../engineering/ACCOUNT_LIST_HTTP_VERIFICATION.md)로 격리 구현했다. Core 목록 issuer/authority·relay와 Main 연결은 미구현이다.
운영 key/Member/DB·전체 writer/복구·SLO와 실제 AL-A01~12는 별도다. 정책을 재승인하지 않는다.

## 소비할 schema

| 계약 | Source | Go/Core 적용 |
|---|---|---|
| public 목록 | [core-api.yaml](https://github.com/refinvest-dev/context/blob/04a5b3d7aacb4ed8117eb75b051eb1c76c9823d4/openapi/core-api.yaml)의 GET /trading-accounts | browser 인증 유지. 목록 전용 page/size·응답·오류를 Core가 제공 |
| internal 목록 | [Owner Query](https://github.com/refinvest-dev/context/blob/04a5b3d7aacb4ed8117eb75b051eb1c76c9823d4/openapi/drafts/trading-review-owner-query.yaml)의 GET /internal/trading-review/v1/accounts | service/위임 AND·목록 scope/operation·Go 현재 Guard·명시 DTO |
| authority | [Member Authority](https://github.com/refinvest-dev/context/blob/04a5b3d7aacb4ed8117eb75b051eb1c76c9823d4/openapi/drafts/trading-review-member-authority.yaml)의 기존 POST | 기존 audience·두 단일 scope와 원 검증 결과의 정확 binding |

기존 넓은 Account/Book DRAFT의 목록 read scope/audience를 새 구현의 근거로 사용하지 않는다.
기존 단건 두 GET의 parameter/response는 유지했고 scope/16KiB annotation만 명시했다.
public shared PageParam/SizeParam/PageMetadata·단건 TradingAccount schema와 다른 operation은 유지한다.
목록전용 TradingAccountListPageParam/SizeParam·TradingAccountPage/TradingAccountListItem/Error를 소비한다.

## Query/Result·API DTO 경계

기존 [ListAccountsQuery/AccountPage](../../internal/modules/tradingrecord/contract/ownerquery/list_accounts.go)는 유지한다.
HTTP는 raw query를 한 번 UTF-8 decode한 뒤 허용 key·정규 ASCII·중복·범위와 미지정 기본값을 검사한다.
page0~2,147,483,647·size1~100을 검증하고 int64 Query로 변환한다. Core의 offset도 곱셈 전 Long으로 확장한다.
framework가 빈 값/중복/비정규 숫자를 먼저 정상화한 결과를 검증 완료로 해석하지 않는다.

API DTO는 정확한 items/page/size/total이며 Aggregate/DB row/내부 Result를 직접 serialize하지 않는다.
id는 canonical int64 string, total은 lossless int64 integer다. exponent/fraction/Double 경유를 허용하지 않는다.
page/size echo·items 수/total·numeric ID 중복/상한·UTC timestamp/안정 정렬을 검증한다.
schema만으로 raw query·duplicate JSON member·문자열 ID numeric upper bound·cross-field 관계가 모두 증명되지는 않는다.
Core/browser의 total 처리를 JSON number 선언만으로 무손실이라고 주장하지 않는다.

## 보안·조립

기존 audience에 목록 scope trading-review:owner:accounts:list와 별도 caller operation 허용을 연결한다.
기존 ReadAllowed/미지정·단건 scope를 상속하지 않는다. Core issuer·Go verifier·Core authority·Go reply binding이 모두 새 scope를 이해해야 한다.
schema-valid authority response라도 검증한 원 token/route의 scope·checkId/hash/identity와 다르면 거절한다.
Expected에 외부가 채운 값을 그대로 믿지 않고 route의 지원 profile·검증 결과를 typed 내부 능력으로 전달한다.
원격 authority는 업무 Tx 밖에서 요청당 한 번 확인하고, Application의 필수 authorize 주입에 default allow나 중복 remote check를 만들지 않는다.
module root→internal/composition의 작은 소비자 조립을 유지하며 실제 소비자 없는 새 공통 layer/port를 미리 생성하지 않는다.

## Decoder·수명

단건16KiB·item16KiB·목록2MiB·최대100개를 각각 검사한다. 목록 cap을 기존 단건 전역 상수에 적용하지 않는다.
Go는 값/항목/누적 크기를 제한한 뒤200을 쓴다. Core는 선언/stream 길이를 각각 제한하고 거절 시 body subscription을 실제 취소한다.
Core의 JSON depth3/token4096 기술안은 유효100개/escape/크기 경계로 검증해 확정한다.
데이터 모델을 compact하게 재직렬화한 크기와 실제 수신 bytes(공백/escape 포함)를 혼동하지 않는다.
request budget은 authority·SQL·본문 수신·응답 검증/encoding을 포함한다. item 단위 취소/deadline 확인과 소유 drain/join을 유지한다.
전체 cap·time budget의 유한성을 heap/OS/SLO 수용으로 확대하지 않는다.

오류는 YAML의 status/code/message/retryable·no-store를 소비한다. 내부 인증/서비스 권한은 public502,
실제 Member 거절403·authority/owner unavailable503·deadline504, malformed/unknown upstream도502다.
삭제된 Account는 count/items에서 제외하므로 목록404/410은 정상 오류가 아니다. 선택된 proxy 실패는 legacy fallback하지 않는다.
public Go-proxy runtime false 표기는 기존 Core legacy route를 삭제하는 것이 아니며 명시 목록 준비/선택과 실제 운영 전환은 후속이다.

## 수용과 다음 구현

[정적 검토 기록](../../engineering/ACCOUNT_LIST_WIRE_REVIEW.md)에 query/schema/관계·profile/authority mismatch·변경 보존의 결과와 제약을 둔다.
Context의 Python reference를 Go production parser/verifier/serializer로 import하지 않는다.
Core 목록 issuer/authority·bounded proxy/Controller와 [양쪽 Main 선택/수명](../../engineering/ACCOUNT_LIST_RUNTIME_VERIFICATION.md)은 구현했다. [실제 서비스 수용 지도](../../engineering/ACCOUNT_LIST_SERVICE_ACCEPTANCE.md)에서 일반 Main/snapshot 증거와 남은 운영 경계를 확인한다.
AL-A01~12의 서비스 전체 수용은 열려 있다. Go component의 해당 assertion과 잔여 경로는 [새 검증](../../engineering/ACCOUNT_LIST_HTTP_VERIFICATION.md)으로 구분한다. 기존 단건/PG/Main/fleet/transport 성공을 목록 성공으로 합산하지 않는다.
