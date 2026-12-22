# Normalization 원본 읽기 grant 격리 구현 검증

[Go Normalization Worker 인수 설계](https://github.com/refinvest-dev/trading-review-api/pull/239)의 S1이다.
원본 복호화 읽기, 단일 사용 grant의 발급·소비, redemption handler와 조립을 구현했다.
**Main에는 연결하지 않았다.** route mount와 설정 key 이름은 미정이며 Worker·Compute 호출은 없다.

## 구현

| 위치 | 내용 |
|---|---|
| [`contract/artifactgrant`](../internal/modules/tradingrecord/contract/artifactgrant/artifactgrant.go) | 발급 Command/Result, redemption 결과, 거절 구분, route prefix |
| [`normalization/internal/application`](../internal/modules/tradingrecord/normalization/internal/application/issue_grant.go) | 발급(적격 조회 → Tx 밖 객체 확인·token 생성 → 기록 Tx)과 [소비](../internal/modules/tradingrecord/normalization/internal/application/redeem_grant.go) |
| [`adapter/postgres`](../internal/modules/tradingrecord/normalization/internal/adapter/postgres/grant.go) | 적격 조건, 부모 공유 잠금, `INSERT ... SELECT`, 단일 사용 `UPDATE ... RETURNING` |
| [`granttoken`](../internal/modules/tradingrecord/normalization/internal/adapter/granttoken/token.go) | 32 byte 난수 + HMAC-SHA256 token, 저장은 SHA-256 hex |
| [`rawlocal.Reader`](../internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal/reader.go) | 쓰기 능력이 없는 RIA1 복호화 읽기. 크기·SHA-256 확인 후 반환 |
| [`adapter/http/artifactgrant`](../internal/modules/tradingrecord/normalization/internal/adapter/http/artifactgrant/handler.go) | `GET /internal/trading-review/artifact-grants/{token}` |
| [`normalization.NewGrants`](../internal/modules/tradingrecord/normalization/grant.go) | 신뢰된 조립용 공개 API |

## 규칙

- 적격 조건: Account·Book `ACTIVE`, Session `VALIDATING`이며 삭제 대기가 아님, Session의 active Run이 dispatch를 소유,
  attempt token·삭제 세대 일치, Artifact `ACTIVE`와 object key 보존. Run status는 `DISPATCH_PENDING`·`SUBMITTED`·
  `RUNNING`·`RETRY_WAIT`만 허용한다. 마지막 status 조건은 Core SQL에는 없는 추가 제한이다.
- 발급 실패 구분: 조건 상실 `ErrNotIssuable`, descriptor 불일치 `ErrIdentityConflict`, 원본 만료
  `ErrSourceExpired`, 만료 전 객체 부재 `ErrSourceMissing`(만료로 기록하지 않음), 그 외 `ErrUnavailable`.
- 기록 Tx는 Account → Book → Session을 `FOR SHARE`로 잠근 뒤 같은 조건의 `INSERT ... SELECT`를 실행한다.
  부모를 먼저 잡은 삭제 접수가 있으면 그 commit을 기다리고 발급하지 않는다.
- 유효 시간은 4분 30초이며 원본 만료 시각을 넘지 않는다. Context 상한은 5분인데 Compute가 자기 DB 시각 + 5분을 넘는
  grant를 거절하므로, Go 시계가 앞서는 오차를 30초까지 흡수한다(S3에서 조정).
- redemption은 한 문장으로 모든 현재 조건을 다시 확인하고 `consumed_at`을 먼저 commit한다. 부모 잠금은 잡지 않으므로
  아직 commit되지 않은 삭제보다 먼저 실행된 소비는 유효하다. 이후 읽기 실패에도 grant를 되살리지 않는다.
- 위조·만료·사용됨·부적격은 구분하지 않고 404, 소비 뒤 읽기 실패는 503이다. 응답은 `no-store`이며
  token·URL·object path를 로그에 남기는 코드는 없다.
- token secret은 32 byte 이상, access URI의 base는 path가 없는 `https` origin만 허용한다.
- 평문은 전체를 메모리에 둔다. 동시 본문 수는 `MaxConcurrent`로 제한하고 `Close` 때 buffer를 지운다. 소비 뒤
  slot을 기다리다 요청 기한을 넘기면 503이며 grant는 사용된 상태다.

## 증적

단위 test:
[token](../internal/modules/tradingrecord/normalization/internal/adapter/granttoken/token_test.go),
[reader](../internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal/reader_test.go),
[Use Case](../internal/modules/tradingrecord/normalization/internal/application/grant_test.go),
[handler](../internal/modules/tradingrecord/normalization/internal/adapter/http/artifactgrant/handler_test.go).

[PostgreSQL 통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/artifact_grant_test.go):

- 업로드 저장 writer가 만든 암호문을 redemption이 같은 byte로 한 번만 전달하고, 저장 값은 token hash다.
- 같은 token의 동시 8건 중 1건만 성공한다.
- 발급 뒤 Account·Book·Session 삭제 대기, Session status·세대, attempt token, Run status, 원본 삭제 대기·만료,
  grant 만료·role·hash를 각각 바꾸면 404다. 되돌리면 같은 grant가 성공하므로 거절은 grant를 소비하지 않는다.
- 실제 Raw-only 삭제 접수 commit 뒤에는 404이고 새 발급도 거절한다.
- 다른 dispatch·attempt·세대·role·hash, 객체 부재, 원본 만료의 발급 거절은 행을 남기지 않는다.
- Book을 잠근 삭제 transaction이 있으면 발급이 기다린 뒤 거절한다.

2026-12-18 로컬 Windows(Go 1.27.4, 임시 PostgreSQL 17) 결과:

- `go vet ./...`, 새 파일의 gofmt(LF 기준), import 경계 test 통과.
- `go test ./...`: 통합 test 외 package 통과. 통합 test는 `accountcreate`·`accountlist`·`bookcreate`·`booklist`·
  `owneradmission` 통과. `bookdeletion`은 한 번에는 5분 제한을 넘겨 `^TestAccount`와 나머지로 나눠 모두 통과했다
  (약 263초·347초). `importcreate`는 Main listener를 띄우는 test 하나가 첫 실행에서 실패했고 단독 재실행은 통과했다.
- `-race`는 로컬에서 test binary가 시작하지 못해(`0xc0000139`) **미실행**이다. CI 결과로 확인한다.

## 확인하지 않은 것

- Account·Book·Session 삭제는 실제 삭제 접수가 아니라 해당 column을 직접 바꿔 확인했다.
- 업로드 HTTP와 Core key 봉투 대신 같은 저장 writer와 test wrapping key를 사용했다.
- Compute의 실제 fetch, 실제 server의 mount·drain·access log, 최대 크기 원본의 heap·동시성 측정은 없다.
- 운영 DDL의 grant table은 Core migration이 소유한다. 이 test의 schema는 설치 migration이 아니다.
