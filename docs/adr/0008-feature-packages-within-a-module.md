# ADR-0008 — 업무 모듈 안의 기능 package

상태: **채택(2026-12-23)**. 구조 재검토 후 `tradingrecord`의 삭제 기능부터 적용하라는 사용자 요청에 따라 시범 채택했다.
이후 사용자 결정으로 [정규화](#정규화-확대)·[Import](#import-확대)·[Account/Book](#accountbook-확대)까지 확대해 `tradingrecord`의 Application·Port·Adapter 이전을 마쳤다([결과](#적용-결과)).
같은 날 사용자 결정으로 [`analysis`](#analysis-확대)에도 적용했다.
`tradingrecord`의 domain은 [단계별로 기능 안으로 옮기는 중이다](#domain-이전).
[ADR-0004](0004-explicit-module-composition.md)의 명시적 DI·자원/Tx 수명은 유지하고, 조립 위치와 폴더 기준만 넓힌다.

## 문제

- `tradingrecord` root에 operation별 공개 파일 22개, `internal/composition`에 43개가 평면으로 쌓였다. root 파일 대부분은 composition으로 전달만 한다.
- 한 기능의 코드가 `application`·`port`·`adapter`·`composition`에 흩어져 변경 범위를 찾기 어렵다.
- Go의 중첩 `internal`은 모듈 밖만 막는다. 같은 모듈 안에서는 다른 기능의 SQL이나 Application을 import해도 컴파일된다.

## 결정

1. 업무 모듈은 `tradingrecord`와 `analysis` 둘로 유지한다. 기능 package는 모듈이 아니며 `module.go`를 두지 않는다.
   여러 기능을 묶는 공개 조립이 없는 모듈은 root package 없이 둘 수 있다.
   Account·Book·Import·정규화·삭제는 같은 Tx와 Guard를 공유하므로 독립 모듈로 나누지 않는다.
2. 기능은 `<module>/<feature>/`에 공개 조립 package 하나를 두고, 구현은 `<feature>/internal/{domain,application,port,adapter}`에 둔다.
   실제로 필요한 계층만 만든다.
3. 공개 조립 package는 Options와 생성/binding 함수를 제공하고 자기 `internal`을 직접 연결한다. 세부 연결은 unexported로 두며
   root나 `internal/composition`을 거치는 전달 함수를 새로 만들지 않는다. pool/Runner/Scope는 인자로 빌려 쓰고 닫지 않는다.
4. 공개 조립 package를 import할 수 있는 곳은 `bootstrap`·자기 모듈 root·자기 모듈 `internal/composition`뿐이다.
   다른 업무 모듈과 Workflow는 계속 `contract`만 사용한다. 기능끼리 서로의 공개 package를 import하지 않는다.
5. 기능 package는 모듈 root·`internal/composition`·`bootstrap`을 import하지 않는다. 여러 기능을 묶는 조립은 root와 `internal/composition`이 맡는다.
6. 둘 이상의 기능이 실제로 쓰는 코드만 `<module>/internal`에 둔다. 아직 옮기지 않은 기능의 domain·adapter도 현재 위치에서 사용한다.
   옮기지 않은 기능의 Application은 호출하지 않는다.
7. 이전은 의존받지 않는 기능부터 한다. 이동 PR에는 동작 변경을 섞지 않는다.
8. 여러 기능의 fixture를 함께 쓰는 통합 테스트가 기능의 `internal`을 직접 확인해야 하면 `<feature>/testsupport`에 필요한 함수만 연다.
   실행 코드는 이 package를 import하지 않는다. 기능의 두 번째 공개 package는 이것만 허용한다.

```text
tradingrecord/
  module.go                  # Module과 여러 기능을 묶는 공개 조립
  deletion/                  # 기능의 공개 조립 package
    book.go
    internal/
      application/  port/  adapter/
  contract/                  # 다른 모듈·Workflow가 쓰는 계약
  internal/                  # 공유 코드와 여러 기능을 묶는 composition
```

## ADR-0004와의 관계

| ADR-0004 | 기능 package에서의 적용 |
|---|---|
| 상세 연결은 자기 `internal/composition`에 둔다 | 기능 package가 자기 연결을 직접 소유한다. 옮기지 않은 기능은 기존 규칙을 유지한다 |
| 별도 공개 조립 package를 두지 않는다 | 채택 당시 root 하나로 충분했다. 이후 root와 composition이 커져 기능별 공개 package를 허용한다 |
| root → composition → Application/Adapter 방향 | 유지. `bootstrap`/root/composition → 기능 package → 자기 `internal` 방향을 추가한다 |
| 명시적 생성자·Tx-bound capability·자원 소유 | 변경 없음 |

## 대안

| 대안 | 판단 |
|---|---|
| root 파일만 병합 | 파일 수는 줄지만 기능 코드는 계속 흩어진다 |
| Account·Book 등을 독립 모듈로 분리 | 발행·삭제가 여러 테이블을 한 Tx에서 바꾸므로 계약과 Tx 연결만 늘어난다 |
| `<module>/internal/<feature>`로만 묶기 | 응집도는 얻지만 기능 사이의 은닉은 테스트에만 의존한다. 시범 비용이 크면 다시 검토한다 |
| domain을 기능의 `internal` 밖에 공개 | 필요한 ID·상태 규칙보다 넓게 열린다. 공유할 값만 `<module>/internal`로 분리한다 |

## 시범 범위와 판단

첫 시범은 `deletion`만 옮긴다. Account/Book domain·`bookscope`·파일 저장소 adapter는 현재 위치를 유지한다.
SQL·잠금 순서·Tx 경계·오류·HTTP 동작·`contract`·Workflow는 바꾸지 않는다.

- 계속: 삭제 변경이 주로 `deletion/`에서 끝나고, `internal`을 우회하려는 공개 타입이나 변환 코드가 거의 없다.
- 중단: 공개 함수가 이전보다 늘거나, 나머지 domain을 숨기는 공유 타입·테스트 분리 비용이 이득보다 크다.

중단해도 일부 기능만 분리된 상태는 이 규칙과 ADR-0004를 함께 만족한다.

### 정규화 확대

삭제 시범의 파일 배치를 확인한 뒤 사용자가 다음 기능의 이전을 결정했다. 삭제의 공개 함수·타입은 32개에서 39개로 늘어 중단 신호에 해당했고,
변경이 기능 안에서 끝나는지는 아직 확인하지 못했다. 이 상태를 알고 확대한 것이며 기준을 충족했다는 기록이 아니다.

- 옮긴 것: dispatch·poll·수신/발행·ACK·cleanup·읽기 grant의 Application·Port·PostgreSQL/Compute adapter·grant HTTP handler와 조립.
- 남긴 것: 당시 `internal/domain/normalization`은 Import 검증과 분석 revision 조회도 썼다. 이후 처리는 [Domain 이전](#domain-이전)에 적었다. 파일 저장소 adapter와 그 Port는 Import·삭제와 공유한다.
- 공개 함수·타입은 root의 17개에서 12개로 줄었다. 통합 테스트용 `testsupport` 함수 2개는 따로 센다.

### Import 확대

정규화 이전 결과를 확인한 뒤 사용자가 Import를 다음 대상으로 정했다. 크기가 커서 네 단계로 나눠 옮겼다.

- 옮긴 것: 생성·검증·업로드/등록·복구·조회의 Application·Port·PostgreSQL adapter와 조립, pin 공급 adapter(`importpins`, `pinidentity`)와 그 Port, HTTP handler.
- 남기는 것: Import의 ID·원본·버전 타입은 삭제·정규화·파일 저장소도 쓴다([공유 값](#domain-이전)). 파일 저장소 adapter와 `ownertransport`도 공유한다.
  위임·권위 확인과 결합하는 HTTP 생성자 3개는 root와 `internal/composition`이 맡는다.
- 공개 이름은 root의 27개에서 `importing` 23개와 root 3개로 바뀌었다. 전체 수는 거의 줄지 않았고, root에서 빠진 것이 주된 효과다. 오류 주입 테스트가 Store와 Use Case를 직접 조립하므로
  `testsupport`에는 10개를 열었다. pin 값은 타입을 하나씩 열지 않고 준비 함수 하나로 만든다. 더 늘려야 하면 테스트 구조를 먼저 다시 본다.

### Account/Book 확대

Account와 Book은 생성 둘과 조회 하나로 나눠 옮긴다. 생성과 조회는 서로 부르지 않는다. 반대로 두 대상의 조회는 한 덩어리다.
Book 조회가 부모 Account를 같은 SQL에서 확인하고 행 타입을 함께 쓰며, HTTP handler 하나가 GET 네 개를 처리한다.

- 옮긴 것: 단건·목록 조회의 Application·Port·PostgreSQL adapter·HTTP handler와 조립을 `ownerread`로 옮겼다.
  root의 `Module.Bind`는 `ownerread.Bind`가 대신한다. 호출하는 곳이 없던 `NewOwnerReadHTTP`는 제거했다.
- 두 생성의 Application·Port·PostgreSQL adapter·HTTP handler와 조립을 `account`와 `book`으로 옮겼다. root의 `NewAccountCreator`·`NewBookCreator`는 각 package의 `NewCreator`가 대신한다.
  위임·권위 확인과 결합하는 `NewAccountCreateHTTP`·`NewBookCreateHTTP`는 root와 `internal/composition`에 남는다. 요청별 authority revision이 필요해 `internal/composition`이 `NewCreator`를 호출한다.
- 남기는 것: 당시 삭제·Import도 쓰던 `internal/domain/account`와 `internal/domain/book`. 이후 처리는 [Domain 이전](#domain-이전)에 적는다. `ownertransport`와 위임 gate도 공유한다.
- Account/Book의 공개 이름은 처음 16개에서 19개(`ownerread` 5, `account` 4, `book` 4, root 6)로 늘었다. 통합 테스트용 `testsupport`에는 각각 6개를 열었다.
  위 중단 신호에 해당하지만, 사용자가 증가를 미리 알고 root 정리를 택했다.

### 적용 결과

- root의 Go 파일은 22개에서 3개(`module.go`, `owner_admission.go`, `analytics_revision.go`), `internal/composition`은 43개에서 6개가 됐다(테스트 제외).
- `internal/composition`에는 위임·권위 확인과 여러 기능을 묶는 연결, 분석이 쓰는 revision 조회 조립만 남았다.
  revision 조회는 소유 기능이 뚜렷하지 않아 root와 `internal`에 둔다.
- 줄어든 것은 평면 파일 수와 다른 기능의 구현을 잘못 import할 가능성이다. 공개 이름 수는 삭제와 Account/Book에서 늘었다.
  기능 변경이 자기 package 안에서 끝나는지는 이후 실제 변경으로 확인한다.

### Analysis 확대

`analysis`는 root 파일 2개와 `internal/composition` 파일 4개뿐이어서 `tradingrecord`와 같은 문제는 없었다.
분석 접수·Worker·조회가 들어오기 전에 배치 기준을 맞추려고 사용자가 이전을 결정했다.

- 삭제 참여의 PostgreSQL adapter 3개와 조립은 `analysis/deletion`, 분석 입력의 domain·Application·고정 vector와 조립은 `analysis/input`으로 옮겼다.
- root의 `Module`과 `internal/composition`은 남는 내용이 없어 제거했다. 여러 기능을 묶는 조립이 생기면 root에 다시 만든다.
- 공개 이름은 11개에서 9개(`deletion` 7, `input` 2)로 줄었고 `testsupport`는 필요하지 않았다.
- 분석 config와 hash를 접수도 쓰게 되면 6번 규칙에 따라 `analysis/internal/domain`으로 옮긴다.
- 후속(2026-12-23): 접수는 처음부터 `analysis/admission`에 두고, config·VersionSet을 `analysis/internal/domain`으로 옮겼다.
  접수가 읽는 Revision 잠금은 `tradingrecord/analysisadmission`이 공개 contract로 제공한다.
- 후속(2026-12-23): 상태·목록 조회는 `analysis/runquery`, 세 operation의 HTTP는 `analysis/ownerhttp`에 두었다. 두 기능이 함께 읽는
  `Run`과 행 해석은 `analysis/internal`로 옮겼다. 조회가 쓰는 현재 접근은 `tradingrecord/analysisaccess`가, 위임 확인은
  `contract/owneradmission`의 `Authorize`가 공개 contract로 제공한다.
- 후속(2026-12-23): 입력 파일 저장과 Run binding은 `analysis/preparation`에 두었다. 입력 생성은 `contract/analyticsinput`의
  `Build`로 받고 `analysis/input`을 import하지 않는다. Revision 파일의 잠금·삭제 표식은 `tradingrecord/contract/revisionfiles`로 빌린다.
- 후속(2026-12-24): 선점·lease와 Compute create 제출은 `analysis/submission`에 두었다. 파일 준비·복구와 grant 발급은
  `contract/preparation`·`contract/inputgrant`의 함수로 받고 `analysis/preparation`을 import하지 않는다. 단계 진입점과 오류는
  `contract/submission`이 공개한다.
- 후속(2026-12-25): 확인한 job의 status 조회와 terminal 반영은 `analysis/tracking`에 두었다. 제출과는 선점 phase와 Run 상태의
  조건이 달라 claim 흐름을 함께 쓰지 않는다. tick과 오류는 `contract/tracking`이 공개한다.
- 후속(2026-12-25): 완료 job의 결과 수신·검증·staging은 `analysis/publication`에 두었다. 발행과 ACK(U11)도 여기에 더했다.
  Book의 최신 분석 포인터는 `tradingrecord/analysisadmission`이 같은 Tx의 capability로 읽고 쓴다.
  내려받은 payload는 `tradingrecord/contract/revisionfiles`의 암호화 spool을 빌려 둔다. tick과 오류는 `contract/publication`이 공개한다.
- 후속(2026-12-26): 발행한 결과의 조회는 `analysis/resultquery`에 두었다. 접근 순서는 `runquery`와 같지만 읽는 결과와 오류가 달라
  따로 둔다. 두 조회가 함께 쓰는 Run 한 건의 읽기는 `analysis/internal`의 `runrow`로 옮겼다. 분석한 Revision의 capability와 품질 값은
  새 `tradingrecord/analysisreview`가 공개 contract로 제공한다. 그 품질 투영은 ImportSession 조회와 함께 쓴다.
- 후속(2026-12-28): 발행된 Revision의 소유자 조회(ADR-103)는 `tradingrecord/ledgerread`에 두었다. 읽기만 하므로 발행 상태를 바꾸는
  `normalization`과 나눴고, 같은 품질 투영을 쓴다. 결과와 오류는 `contract/ledgerrevision`이 공개한다.

### Domain 이전

Aggregate를 소유한 기능의 `internal/domain`으로 옮긴다. 다른 기능에는 Aggregate 대신 ID·값·순수 규칙만 공유한다.
첫 단계로 여러 기능이 쓰는 값을 Aggregate에서 떼어 `tradingrecord/internal/domain`의 작은 package로 나눴다.

| 공유 package | 내용 |
|---|---|
| `ident` | `OwnerID`, `AccountID`, `BookID`, `SessionID` |
| `lifecycle` | Account/Book의 상태·삭제 세대 규칙과 공통 오류. ImportSession·Artifact 상태는 의미가 달라 쓰지 않는다 |
| `accountstate` | 행 잠금으로 읽은 Account의 저장 상태·무결성 검사와 소유자 조회 허용 규칙(`Scope`). Account·Book 생성, 삭제, Import, 조회가 쓴다. 생성과 변경 규칙은 `Account`에 남는다 |
| `bookstate` | 행 잠금으로 읽은 Book의 저장 상태와 무결성 검사. Book 생성·삭제·Import가 쓴다. 생성과 변경 규칙은 `Book`에 남는다 |
| `versionset` | Import가 고정하고 정규화가 hash에 쓰는 버전 묶음 |
| `rawartifact` | 원본 파일 역할·크기·hash·암호화 위치 값 |
| `displayname` | 표시 이름 규칙(기존) |

이 package들은 표준 라이브러리와 서로만 import한다. 둘 이상의 기능이 지금 같은 의미로 쓰고 함께 바뀌어야 하는 값만 넣는다.

| 단계 | 이동 | 먼저 풀 의존 | 상태 |
|---|---|---|---|
| 1 | 공유 값 분리 | 없음 | 적용 |
| 2 | `Session` → `importing/internal/domain` | 통합 테스트의 `Session` 생성 | 적용 |
| 3 | `Book` → `book/internal/domain` | `Session` 생성과 Import Store의 부모 입력, `bookscope`의 `book.Snapshot`, 조회의 `book.Scope` | 적용 |
| 4 | `Account` → `account/internal/domain` | `Book` 생성의 부모 입력, `bookscope`의 `account.Snapshot`, 삭제·Import의 `account.Restore` 검사, 조회의 `account.Scope` | 적용 |
| 5 | 정규화의 결과 검증 규칙 → `normalization/internal/domain` | 저장된 Run을 읽는 `VersionSet`, revision 조회가 쓰는 구역 이름, 통합 테스트의 결과 규칙 사용 | 적용 |

2단계에서 `Session`과 `Policy`를 옮겼다. `Session`을 직접 만들던 통합 테스트 2개는 이미 열린 Use Case와 Store를 감싸는 방식으로 바꿔
`importing/testsupport`는 10개를 유지한다.

3단계는 의존 분리와 파일 이동으로 나눈다. 의존 분리에서 다음을 바꿔 `Book`을 쓰는 실행 코드가 `book` 기능만 남은 뒤 파일을 옮겼다.

- `bookscope`와 삭제·Import는 `Book` 대신 `bookstate.Snapshot`을 읽는다. 잠금 순서와 SQL은 그대로다.
- `Session`은 부모로 `importing/internal/domain`의 `BookParent` 값을 받는다. 저장된 Book 전체의 검사는 Import Store가 잠금 안에서 한다.
  `BookParent`는 ID·소유자·ACTIVE 상태만 다시 확인하므로, 값만으로 저장된 Book이 온전하다는 증거가 되지 않는다.
- 조회 권한 규칙 `book.Scope`는 조회만 쓰므로 `ownerread/internal/domain`의 `BookScope`로 옮겼다.
- 통합 테스트가 Store를 감싸려면 `Book` 타입 이름이 필요해 `book/testsupport`에 하나를 더 열었다(7개). `Book`을 직접 만들던 테스트는 Use Case로 바꿨다.

4단계도 같은 순서로 나눈다. 의존 분리에서 다음을 바꿔 `Account`를 쓰는 실행 코드가 `account` 기능만 남은 뒤 파일을 옮겼다.

- `bookscope`와 삭제·Import는 `accountstate.Snapshot`을 읽고, `account.Restore` 대신 그 값의 무결성 검사를 부른다. 검사 조건은 같다.
- `Book`은 부모로 `book/internal/domain`의 `AccountParent` 값을 받는다. 저장된 Account 전체의 검사는 Book Store가 잠금 안에서 한다.
- `account.Scope`는 `Book`과 달리 공유 값에 둔다. Account 생성의 재요청 응답과 조회가 같은 허용 규칙을 쓴다.
- 통합 테스트가 Store를 감싸려면 `AccountParent` 이름이 필요해 `book/testsupport`는 8개가 됐다. 같은 이유로 `Account` 이름을 연 `account/testsupport`는 7개다.

5단계는 정규화 규칙의 일부만 옮겼다. `internal/domain/normalization`에는 두 가지가 섞여 있었다.

- 결과 검증(`result`, `result_canonical`, `supplement`, `outcome`)은 `normalization`만 쓰므로 옮겼다.
- Run 생성과 저장 형식(`admission`, `identity`, `keys`, `policy`, `retry`, `submission`, `version_set`, `text`, `canonical`)은
  Import가 쓰고 정규화가 읽는 같은 형식이라 `internal/domain`에 둔다. 이것까지 숨기면 Import가 입력·결과 타입을 복제하고 변환해야 한다.
  역할이 드러나도록 package 이름을 `normalizationrun`으로 바꿨다. 기술 package를 쓰므로 위의 공유 값에는 넣지 않는다.

의존은 결과 검증에서 Run 형식으로만 향한다. 의존 분리에서 `VersionSet`과 구역 이름 `AnalyticsInputSupplement`를 Run 형식의 파일로 옮겼다.
통합 테스트는 저장되는 구역 이름과 오류 코드를 문자열로 직접 확인하고, JSON 처리는 `platform/canonicaljson`을 쓴다.
결과 값 규칙을 쓰는 통합 테스트를 위해 `normalization/testsupport`는 2개에서 8개가 됐다.

3·4단계는 잠금과 무결성 검사 코드의 입력·반환 타입을 바꾸므로 파일 이동과 나누고, 검사 조건과 오류가 같은지 PostgreSQL 테스트로 확인한다.
공유 값이나 변환 코드가 줄어드는 결합보다 커지면 그 단계에서 멈추고 Aggregate를 `internal/domain`에 둔다.

## 검사

`internal/architecture`가 위 4~6번과 8번의 직접 import와 기능 `internal`의 계층 규칙을 금지/허용 사례로 검사한다.
기능 `internal`의 외부 접근은 Go 컴파일러가 막는다. 간접 의존이나 업무 동작의 보존을 증명하는 검사는 아니다.
