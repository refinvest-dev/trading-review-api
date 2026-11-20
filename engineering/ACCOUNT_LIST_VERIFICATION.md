# ListAccounts 격리 구현·검증 기록

검증일: 2026-11-17. 기준 Go main `f412eabf1246d94726bab955523835b12a3c8923`(착수 범위 Go #85 병합).
[착수 검토](../docs/design/account-list-implementation.md)의 **Application·조회 전용 Reader·같은 Tx 조립·격리 PostgreSQL** 범위를 구현했다.
업무 HTTP·실제 Member 권위·ListBooks·migration/운영 인계는 활성화하지 않았다.

## 실제 구현

| 위치 | 실제 책임 |
|---|---|
| [Query/Result](../internal/modules/tradingrecord/contract/ownerquery/list_accounts.go) | 내부 ListAccountsQuery와 AccountPage. 기존 Account value projection을 재사용하고 새 public wire를 만들지 않음 |
| [Application](../internal/modules/tradingrecord/internal/application/ownerquery/list_accounts.go) | canonical owner·page/size·checked offset, 매번 authority 확인, 작은 Tx-bound Reader 사용, 결과 무결성 확인, commit 성공 뒤에만 Result 반환 |
| [목록 Port](../internal/modules/tradingrecord/internal/port/outbound/persistence/account_list.go) | AccountListReader·AccountListTx·Scope와 View를 가진 작은 조회 snapshot. Aggregate/pgx 노출 없음 |
| [PostgreSQL Reader](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery/list_accounts.go) | owner/ACTIVE·ARCHIVED/tombstone의 동일 visible CTE에서 items와 count, 최종 명시 정렬·NULL sentinel·bounded scan |
| [module 조립](https://github.com/refinvest-dev/trading-review-api/blob/e0edf30a0342d70f231faae1e1660023312b2292/internal/modules/tradingrecord/account_list_wiring.go) | 같은 pool/Runner Scope와 필수 AuthorizeOwner. default allow·자동 HTTP mount·새 giant Facade 없음 |
| [Scope.ReadRows](../internal/platform/database/rows.go) | live/matching Scope 검사, 동기 callback, 모든 exit의 Close, callback 오류와 Rows.Err 보존. Scope/rows를 callback 밖으로 보관하거나 병렬 사용하지 않음 |

기존 OwnerReader/Queries의 두 단건 interface를 확장하지 않았다. 같은 ownerquery Reader가 새 소비자 interface도 만족한다.
생성 Store·Domain·ID allocator·기존 Go 파일과 go.mod/go.sum을 변경하지 않았다. 실행에 ID/clock·멱등성/receipt/outbox 테이블은 필요 없다.

실행 순서는 입력 검증 → Tx 밖 필수 authority callback → Runner → 같은 Scope의 단일 목록 SELECT → projection/페이지 검증 → commit → Result다.
authority callback은 명시적인 test stub으로만 검증했으며 실제 인증·위임·Member 철회와 commit 선형화를 증명하지 않는다.

## 보존한 의미와 source 차이

source는 착수 검토의 고정 Core `f7fe434a8d65d0d826d9750da0272cb04f8189a5`, Context `33647a697dab68fe0636f5a8518061cada81f605`를 유지했다.
이번에 Kotlin runtime·Core relay·public API를 실행하지 않았다.

- Core/Go 단건 Account와 같은 ACTIVE/ARCHIVED metadata 범위, owner 필터와 createdAt DESC/id DESC를 유지했다.
- Core 목록 JPQL/countQuery에 없는 owned Account tombstone 제외를 Go에서는 items/total 양쪽의 동일 visible 조건에 적용했다.
  target type·owner가 다른 tombstone은 해당 Account를 숨기지 않는다. 삭제 중/실패 상태도 목록과 total에서 제외한다.
- page와 offset은 checked int64, size는 int32 1~100이다. 미지정 기본값은 향후 inbound 책임이고 size=0은 오류다.
  이 내부 표현을 Core Kotlin Int/public integer의 새 HTTP 허용 범위·page cap 정책으로 채택하지 않는다.
- bigint 2^53 초과 ID와 저장 시각/이름 원문을 보존한다. json map/float64나 새 clock을 사용하지 않는다.
- 빈 owner 목록/범위 밖 page는 nonnil []와 실제 total이다. SQL LEFT JOIN의 NULL sentinel을 ID=0 항목으로 반환하지 않는다.
- 한 statement snapshot의 일관성을 보장하는 경로이며, 서로 다른 page 요청 사이의 고정 snapshot이나 이미 시작된 응답 철회는 보장하지 않는다.

반환 snapshot의 owner/Scope·ID/venue/status·시각/이름·개수·정렬이 모순되면 부분 목록 대신 Unavailable을 반환한다.
조회 실패·취소·Tx 완료 실패를 []/0 성공으로 바꾸지 않으며 driver/원인 오류는 내부 errors.Is/As 연결에 보존한다.
미래 inbound가 이를 raw error 문자열로 직렬화해도 된다는 뜻은 아니다. 새 public 오류 code/status는 추가하지 않았다.

## 수행한 테스트

[Application 단위](../internal/modules/tradingrecord/internal/application/ownerquery/list_accounts_test.go),
[실제 DB/조립](../internal/modules/tradingrecord/tests/integration/accountlist/reader_test.go),
[snapshot/취소](../internal/modules/tradingrecord/tests/integration/accountlist/snapshot_test.go),
[기술 row 수명](../internal/platform/database/rows_test.go)을 실행했다.

| 대상 | 실제 결과 |
|---|---|
| 입력/권위 | owner canonical/overflow, 음수 page·size 0/101·offset overflow 거절, size 1/100·최대 안전 offset, authority 호출 순서·매번 호출·거절/실패·능력 누락·미리 취소된 ctx |
| projection | owner/ID/venue/status·generation·이름/시각·count와 item 수·중복/역정렬 등 손상 응답 거절, nil Reader/Service·Tx 실패에 zero Result |
| 실제 SQL 가시성 | own ACTIVE/ARCHIVED, foreign owner·삭제 상태·tombstone 제외. foreign owner/다른 target type tombstone은 own Account를 숨기지 않음 |
| 페이지/값 | first/last/all·범위 밖·최대 offset·owner 0개, nonnil empty items·total, 동시각 bigint ID tie-break·저장 시각 보존 |
| 실제 snapshot | SQL fixture view 안에서 runtime SELECT를 멈춘 상태의 실제 backend blocker를 관측, 별도 연결 insert/tombstone/deletion state commit. 진행 중 응답은 이전 items/total, 이후 새 응답은 함께 변경된 상태 |
| writer 접근 | 다른 Tx가 Account row의 미commit UPDATE lock을 가진 채로 조회 완료. 미commit 값을 노출하거나 writer lock 완료를 기다리지 않음 |
| 취소/deadline | DB gate에서 실제로 대기 중인 SELECT를 취소/기한 종료. 실패 Result와 원 context 오류·cleanup 관측 보존, 최종 연결 반환·pool 재조회 확인 |
| Tx | missing/closed/foreign Scope·nested Runner, READ COMMITTED 밖 거절. 실제 deferred FK commit 실패 후 성공 Result 억제·fixture 쓰기 rollback |
| row 수명 | 정상·일찍 반환·callback 오류·row/scan 오류·panic·callback 취소·nil callback과 Scope mismatch. Close/Rows.Err·원 오류/panic·pool 자원 정리 |
| 조회의 읽기 성질 | Account/Book·version/generation에 incidental 변경 없음. fixture에 새 멱등성/ID/job relation이 없어도 동작 |

snapshot gate는 **owned fixture 스키마의 view/function·advisory lock**이다. production Reader SQL에 test hook·sleep·새 잠금은 넣지 않았다.
관측된 blocker와 commit/checkpoint로 순서를 확인했고 goroutine은 정상·실패 cleanup 모두 join한다.
이 fixture를 실제 DeletionRequest·전체 writer graph·운영 삭제 수용으로 확대하지 않는다.

### 취소 테스트에서 확인한 정리 경계

최초 취소 검사는 cleanup observer에 오류가 전혀 없고 `AcquiredConns`가 즉시 0일 것을 가정해 실패했다.
실제 실행 중 취소에서 pgx가 연결을 폐기하면 rollback cleanup 오류가 함께 관측될 수 있고 pool destroy가 비동기로 끝난다.
production Runner의 cleanup 오류를 제거하거나 성공으로 바꾸지 않았다. 테스트는 `ErrRollbackCleanup`과 observer의 일치,
원 Canceled/DeadlineExceeded, 제한 시간 안의 실제 acquired 자원 해제·이후 재조회 가능 여부를 검사하도록 수정하고 재실행했다.
정리 오류의 무시나 무제한 대기는 허용하지 않는다.

### 명령과 집계

- 변경 Go 파일 gofmt 검사, go mod tidy -diff(LF 임시 modfile; 원 go.mod/go.sum 보존).
- `go build ./cmd/...`, `go vet ./...`.
- `go test -json -count=1 -timeout=3m ./internal/modules/tradingrecord/... ./internal/platform/database`.
- `go test -count=1 -timeout=90s ./internal/architecture ./internal/platform/identity ./internal/bootstrap`.

모두 통과했다. targeted 합계 **263 pass events / 실패 0 / skip 0**, 이 중 신규 **14개 최상위 그룹·64개 하위 사례**다.
상위/하위 pass event를 합산한 수이며 264개 독립 시나리오라는 뜻은 아니다. 기존 Account/Book·Tx 회귀도 포함한다.
실제 loopback `refinvest_integration`에서 무작위로 생성한 owned fixture schema만 사용·정리했다. 기존 대상 DB를 초기화하지 않았다.

Windows 로컬은 CGO=0이므로 race detector는 실행하지 않았다. PR CI의 실제 head 결과를 별도로 확인하며 로컬 통과만으로 CI/race 성공을 주장하지 않는다.
문서 링크/anchor/고정 source·공백·변경 범위와 사용자/환경 파일 보존을 검사한다. 로컬 로그/증적은 integration의 ignored `.integration-data/`에 보관한다.

## 남은 범위

1. 실제 issuer/위임/Member authority·HTTP req/res·오류/trace·Core 원문 relay와 consumer 왕복, 업무 E2E.
2. ListBooks의 parent/Book archive·pointer·metadata 계약. Account 목록 범위를 그대로 복제하지 않는다.
3. 큰 offset/전체 count·CTE 실행 계획/DB 메모리·부하/SLO. size 제한은 DB count 비용 제한이 아니다.
4. 전체 writer·실제 삭제 요청/철회·운영 snapshot/backup·기존 DB history/ID·Core writer 중단/인계.
5. 실제 commit 응답 유실/UNKNOWN·장애 복구. 주입한 Tx 오류·deferred FK commit 실패를 네트워크 응답 유실 증거로 해석하지 않는다.

Context ADR-074/075는 여전히 미채택이다. 내부 목록 구현/테스트·PR merge를 정책 전체 채택·HTTP/운영 완료로 해석하지 않는다.
