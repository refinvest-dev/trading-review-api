# Account/Book 소유자 조회 검증

구현 범위는 [17번 설계](../docs/architecture/17-account-book-owner-queries.md)다. 공개 HTTP나 인증,
command/migration 인계를 완료했다고 해석하지 않는다.

## Source와 DB 대조

- context: `c7a051d76b95d6a6c25205804869bf11ef00752f`, ADR-072·DOMAIN/TRADING_REVIEW 및 persistence/API/acceptance.
- Core: `272b6b90bb1136ad598ab8eb8f70ec8aa6228c6b`. V1 Account/Book/tombstone, V5 Book pointer,
  Account/Book domain·get service·reader SQL을 대조했다.
- loopback `refinvest_integration`의 public catalog를 read-only Tx로 조회했다. 업무 row/credential은
  수집하지 않았다. [schema profile](account-book-schema-profile.json)에 사용 column과 관측 제약을 기록했다.
- Account owner FK, Book `(account_id, owner_member_id)` composite FK, owned tombstone PK 등을 관측했다.
  `public.flyway_schema_history`는 관측되지 않았다. migration history가 없는 운영 DB라고 단정하지 않으며
  실제 인계 DB/catalog/history·baseline·다른 schema는 별도 gate다. 이번 작업은 migration을 실행하지 않는다.

## 검증 시나리오와 정본 대응

| 검사 | 근거/범위 |
|---|---|
| owner Account/Book projection·외부 owner/없는 ID의 동일 오류·빈 payload | TR-I01, TR-ACC-AUTH-002의 module 수준 Book assertion |
| 2^53 초과 Member ID와 최대 int64 Book ID 보존 | 기존 BIGINT profile, public opaque string 원칙 |
| 삭제 전 미commit snapshot 조회 가능·commit 뒤 fresh query 차단 | TR-ACC-DELETE-006/007의 접근 차단 부분; 실제 삭제 command 완료 검증은 아님 |
| 같은 Tx capability 재조회도 외부 삭제 commit을 다시 반영 | READ COMMITTED; Guard 결과 캐시 방지 |
| 다른 isolation 거절 | 오래된 Tx snapshot의 재사용 방지 |
| owned tombstone의 physical row purge 이후 유지·foreign owner 숨김 | TR-I01/TR-I14, 요청 owner scope 고정 |
| ACTIVE Book의 parent 삭제·소유자/parent/product 불일치 거절 | TR-I01/TR-I02, DB composite FK와 독립 정책 검사 |
| Account ARCHIVED 허용·Book/parent ARCHIVED 미허용 | Core 대조와 미확정 archive policy 기록; 새 제품 acceptance가 아님 |
| nil/종료/다른 pool scope 거절 | ADR-0001, Pool fallback 금지 |
| DB 오류/cancel 시 빈 projection·driver/schema 비노출 | 모듈 공개 오류 경계; wire/auth 오류 검증은 아님 |
| production domain/contract/조립 import 제한, 실제 nested internal import 거절 | Go package 은닉, 새 실제 모듈과 compiler negative fixture |

TR-ACC-AUTH-001의 Review/evidence 전체 또는 삭제 saga 완료를 이 metadata 조회로 대체하지 않는다.
기존 Tx/Guard/queue/transport/race 검사는 함께 유지한다.

## 재현과 실제 결과

로컬 전용 URL로 loopback `refinvest_integration`만 사용하고 `TRADING_REVIEW_REQUIRE_DB=1`로 skip을
막는다. fixture는 `internal/testsupport/postgres`의 무작위 `tr_tx_<24 hex>` schema만 생성/정리한다.
Account/Book fixture는 기존 column/check/composite FK를 사용한 최소 subset이며 Member는 테스트용
stub이다. deletion_request/Revision FK 전체, index·migration 이력·실제 business data는 재현하지 않는다.
이 fixture DDL은 production migration으로 복사하지 않는다.

```sh
gofmt -l cmd internal experiments
go build ./cmd/...
go vet ./...
go test -race -count=1 -timeout=3m ./...
```

Go 1.27.3에서 format/build/vet와 `CGO_ENABLED=0 go test -p=1 -count=1 -timeout=3m -json ./...`가 통과했다.
전체 129 pass event(부모 11개 포함), 말단 118개, test skip/fail 0개다.
일반 로컬 실행이며 race 성공으로 해석하지 않는다. 첫 대상 검사와 중간 전체 검사도 통과했고,
최종 결과는 READ COMMITTED 전제 검사와 실제 production nested internal 거절까지 포함한다.

Linux PostgreSQL 17·race 결과는 이 변경의 PR Actions에서 확인한다. 이전 변경에서의 Windows socket
오류나 race loader 제약과 현재 실행 결과를 구분한다. 문서 상대 링크/fence/공백과 diff도 검사한다.

## 남은 gate

서비스 인증/서명된 위임·Member 상태·Core/Gateway error/trace wire와 snapshot 동기화, 공개 endpoint,
Account/Book 생성·멱등성·UNKNOWN 복구, 실제 쓰기 Guard/SQL·migration baseline 인계는 미구현이다.
삭제 control-plane/외부 purge·Compute/ACK/Analysis·TLS/proxy/OS 장애·서비스 E2E는 이번 검증 범위가 아니다.
archive 정책 미확정과 read-only catalog 조사만으로 G01~G06을 닫지 않는다.
