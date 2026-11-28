# Account 목록 HTTP 정책 적용과 구현 경계

기준일:2026-11-28. 상태: **Context ADR-087 AL-P01~04 채택 적용 설계**.
사용자의 재논의 후 정책 확정 요청을 [고정 Context 정본](https://github.com/refinvest-dev/context/blob/fc4946de726c05eda362bdb21e41105a2cdc4158/docs/TRADING_REVIEW_ACCOUNT_LIST_POLICY.md)에 연결한다.
기존 audience를 유지하고 목록 전용 scope/caller operation을 분리한다. 초안의 별도 account-list audience는 채택하지 않았다.
기존 Application/Reader에 목록용 profile/authority binding·HTTP/DTO·모듈 capability를 격리 연결했다. [새 검증](../../engineering/ACCOUNT_LIST_HTTP_VERIFICATION.md)을 따르며 Core 목록 issuer/authority·relay와 Main 연결은 후속이다.
과거 DRAFT 표기로 이 좁은 정책을 재승인하지 않으며 schema/consumer·실제 수용/운영은 후속이다.

## 채택 시점 source와 적용 경계

| 영역 | 확인한 현재 코드 | 후속 변경 경계 |
|---|---|---|
| Query/Result | [ListAccountsQuery/AccountPage](../../internal/modules/tradingrecord/contract/ownerquery/list_accounts.go)의 int64 page·int32 size·int64 total | 내부 page를 축소하지 않고 확정 HTTP 범위만 검증 |
| Application | [AccountListService](../../internal/modules/tradingrecord/internal/application/ownerquery/list_accounts.go)의 owner/page/offset·필수 권위·동일 Tx | 검증된 Member만 전달. JWT/HTTP type을 Domain/Application에 넣지 않음 |
| DB | [Reader](../../internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery/list_accounts.go)의 동일 statement items/total·Account tombstone 제외 | 기존 read SQL/Tx 경계 유지. 전체 삭제 writer/부하 수용은 별도 |
| ingress | [Gate](../../internal/modules/tradingrecord/internal/adapter/inbound/delegation/gate.go)의 ReadAllowed·단건 두 함수 | 목록용 명시 operation 허용은 미지정 false. read flag 상속 금지 |
| token | [profile](../../internal/modules/tradingrecord/internal/adapter/inbound/delegation/profile.go)의 고정 audience/scope | route가 선택한 pair와 일치하는 검증. arbitrary profile을 caller 인자로 신뢰하지 않음 |
| authority | [Expected](../../internal/modules/tradingrecord/internal/port/outbound/authority/check.go)·[client](../../internal/modules/tradingrecord/internal/adapter/outbound/coreauthority/client.go)·[reply](../../internal/modules/tradingrecord/internal/adapter/outbound/coreauthority/reply.go)의 단건 pair | 검증한 typed profile을 binding에 보존. 원 authority endpoint/request 구조 유지 |
| HTTP | [Handler](../../internal/modules/tradingrecord/internal/adapter/inbound/http/ownerquery/handler.go)·[response](../../internal/modules/tradingrecord/internal/adapter/inbound/http/ownerquery/response.go)는 단건 shape/16KiB | 목록 DTO/array/본문 상한을 분리하고 단건 회귀 |
| 조립 | [Account 공개 API](../../internal/modules/tradingrecord/account.go)와 [internal composition](../../internal/modules/tradingrecord/internal/composition/ownerquery.go) | 공개 facade→private 조립 원칙. List마다 별도 composition tree를 만들지 않음 |

Core `5ed414e45c595c93078b465feaeccc9ac72695bc`의 Controller 목록은 여전히 legacy 경로다.
public page/size는 Int, total은 Long이며 shared OpenAPI page parameter는 범위가 덜 구체적이다.
metadata decoder는 object/depth/token/16KiB에 고정돼 있다. 이를 array에 재사용하거나 cap만 전역 확대하지 않는다.
Web `79b11966c37717f8683a124325f40a990cb28197`의 src/tests 검색에서 목록 전용 consumer를 찾지 못했으나 외부 consumer 부재를 증명하지 않는다.

## AL-P01: 보안 연결

확정 목록 pair는 `aud=refinvest:trading-review:owner-query:v1`, `scope=trading-review:owner:accounts:list`다.
현재 단건 pair는 유지하며 JWT claim 9개/RS256/typ/issuer·actor/TTL/leeway/상한은 Context 정본의 명시 재사용 범위만 따른다.
기존 signing key/service credential을 같은 caller가 사용할 수 있어도 operation 허용은 별도다. 기존 ReadAllowed의 상속/미지정 허용은 금지다.
Core issuer/verifier·Go ingress·authority request/response binding 모두 새 pair를 지원해야 한다.

- service credential 검증→고정 profile/actor·operation 허용→현재 authority→semantic query→기존 ListAccounts를 유지한다.
- 채택 전 Expected/reply는 단건 pair로 고정됐다. 현재는 서버가 선택한 typed Profile을 검증 결과에 보존해 authority 응답과 비교한다.
  기존 단건 상수는 유지하며 zero/unknown profile은 거절한다. 검증한 Member만 Application에 넘긴다.
- Core authority는 기존/목록 pair를 각각 지원하고 실제 검증된 aud/scope를 반환한다. 동일 audience라도 route가 요구하는 단일 scope를 정확히 비교하며 복수/배열/prefix scope를 허용하지 않는다.
- 한 요청의 authority를 ingress와 Application에서 중복 원격 호출하지 않는다. 기존 작은 authorize 함수 주입을 유지하되
  raw OwnerID에 대한 default allow를 추가하지 않는다. 검증된 admission 경로와 조립의 결합을 실제 시험으로 입증한다.
- 목록 권위는 매 요청 확인한다. 서명/profile 실패 때 authority 미호출, authority 거절/장애 때 Reader 미호출을 검증한다.

## AL-P02/03: 입력과 기존 목록 의미

확정 public/internal page는0~2,147,483,647·size1~100, 미지정만0/20이다. 빈 값·중복/unknown key·부호/공백/leading zero·범위 초과를 거절한다.
Core가 허용하던 일부 framework 입력을 좁히는 명시 변경이며 현재 public schema/consumer 반영 전 적용하지 않는다.
Core도 곱셈 전에 Long으로 확장한다. 최대 offset은214,748,364,700이다. 기존 int64 Query/checked offset를 유지하고 framework의 first-value/default 해석으로 malformed query를 정상화하지 않는다.
bounded body/URI/header 방어와 semantic 검사 순서·SQL 미호출을 후속 HTTP 설계에 명시한다.

같은 owner의 ACTIVE/ARCHIVED·Account tombstone 제외와 동일 snapshot count/items·createdAt DESC/id DESC를 유지한다.
Raw-only/Book 삭제는 살아 있는 Account metadata 전체 제외가 아니다. 삭제 commit 뒤 얻는 SQL snapshot과 이미 허용된 응답의 차이를 명시한다.
offset 밖이면200·[]·실제 total, DB/commit 실패는 오류다. count를0으로 보정하거나 항목만 제거한 뒤 옛 total을 반환하지 않는다.
일반 read에 Scope write lock·새 receipt/idempotency/ID 발급을 도입하지 않는다.

## AL-P04: 응답과 수명

API DTO는 items/page/size/total이며 Domain/DB row·내부 AccountPage를 직접 serialize하지 않는다.
ID string과 total int64를 Go/Core에서 무손실 전달하며 page/size echo·배열 개수/중복·정렬을 검증한다.
browser total precision을 현재 wire의 int64 선언만으로 보장하지 않는다. 새 Web consumer는 별도 근거를 확보한다.

확정 목록 cap은2MiB, item 하나는 현재 단건16KiB encoded JSON 한계, 최대100개다. 단건16KiB를 전역 확대하지 않는다.
현재 [단건 writeResult](../../internal/modules/tradingrecord/internal/adapter/inbound/http/ownerquery/response.go)는 새 배열을 처리하지 않는다.
각 항목의 raw 값/UTF-8·JSON 크기와 누적 크기를 제한하고 전체 성공 body 검증 후200을 쓴다.
후속 Core decoder는 depth/array/token/string/전체 bytes를 제한하고 header/stream 거절 시 subscription을 취소한다.
기존 [Main body 검증](https://github.com/refinvest-dev/core-api/blob/5ed414e45c595c93078b465feaeccc9ac72695bc/engineering/OWNER_QUERY_TRANSPORT_VERIFICATION.md)을 목록 성공 증거로 사용하지 않는다.
제안하는 JSON decoder depth는3(root→items array→item object), token 상한은4096이며 실제100개/worst-case encoding으로 확인한 뒤 고정한다.

오류 registry는 Context 정본을 따르며 새 code를 Go에서 독자 추가하지 않는다. collection의 삭제 항목은 제외이고404/410은 목록 전체 정상 오류가 아니다.
unexpected upstream404/410/invalid JSON·본문 초과는 public502, 실제 Member 거절은403, authority/조립 실패는503, 전체 deadline은504다.
고정 안전 message·no-store·trace를 유지하고 challenge/원문 credential/metadata를 오류에 넣지 않는다.
Core의 선택된 proxy 실패는 legacy fallback을 만들지 않는다. 단건 준비 완료만으로 목록을 활성화하지 않는다.
단일 startup Settings·소유 cleanup/admission/drain/pool 순서와 기술 readiness/사용자 권위의 분리를 유지한다.

## 구현 단위와 수용

| 순서 | 단위 | 완료 근거 |
|---|---|---|
| 1 | AL-P01~04 채택 완료. public/internal OpenAPI와 authority scope·consumer/contract map 후속 반영 | 범위/호환성 검토·정적 schema. 실제 실행과 구분 |
| 2 | Go 목록 admission/profile/authority binding·DTO/Handler·module/internal composition | AL-A01~09의 해당 Go/JWT/PG 경로·기존 단건/race·실패/취소 검사 |
| 3 | Core issuer/authority·bounded list proxy/decoder·명시 준비/Controller | profile 왕복·기존 browser/CSRF·단건 회귀·legacy 미호출·body slot/취소 |
| 4 | integration의 실제 Main 목록 수용 | 계약 sync 뒤 AL-A01~12·소유 process/schema/handler 정리·고정 source/미실행 범위 |

AL-A01~12의 서비스 전체 수용은 미완료다. Go 부분 증거와 Core/서비스 잔여 경로는 [capability 검증](../../engineering/ACCOUNT_LIST_HTTP_VERIFICATION.md)으로 구분한다. 기존 PostgreSQL 목록 검증·Core 전체688/PG166·단건 서비스11/Main16/fleet13/transport9를
새 목록 HTTP 수용으로 합산하지 않는다. 운영 자료 미수집을 격리 구현 전체의 중단 이유로 쓰지 않으며,
실제 배포는 Core의 [별도 인계 표](https://github.com/refinvest-dev/core-api/blob/5ed414e45c595c93078b465feaeccc9ac72695bc/engineering/OWNER_QUERY_ACTIVATION_READINESS.md)를 따른다.
Book 목록과 생성/Import·삭제/재처리·Worker는 다음 개별 범위다. 정책 채택 당시 문서 작업과 현재 Go capability 구현을 구분한다. Main/Core routing·기존 SQL/DDL·환경은 이번 capability에서 변경하지 않았다.

후속 [wire/consumer 계약](account-list-wire-contract.md)은 정적으로 반영했다. 기존 in-process/정책/초기 source 기록과 현재 Go 목록 capability의 실제 검증과 Core/Main·AL-A01~12 서비스 전체 수용의 미완료를 구분한다.
