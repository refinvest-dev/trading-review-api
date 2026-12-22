# 모듈 조립과 실행 경계

상태: [ADR-0004](../adr/0004-explicit-module-composition.md)의 **확정 조립 정책**이다. 명시적 생성자/함수 주입과 모듈별 내부 composition을 채택했다.
현재 tradingrecord의 기존 생성/목록·단건 Bind는 내부 composition으로 이전했다. [정책 검토](../../engineering/COMPOSITION_POLICY_REVIEW.md)와 후속 [실제 이전/회귀](../../engineering/COMPOSITION_REFACTOR_VERIFICATION.md)를 구분한다.

## 조립과 업무 실행

조립은 Application·Adapter·기술 자원을 만들고 의존성을 연결해 호출 가능한 함수/capability를 준비하는 작업이다.
예를 들어 `account.NewCreator` 호출은 Create 함수를 만들고, 반환 함수에 Command를 전달해야 실제 Account 생성이 실행된다.
ID generator의 `Next` 메서드 값을 전달하는 것과 `Next(ctx)`로 지금 ID를 할당하는 것도 구분한다.

조립 코드에는 생성자 호출·필수 의존성 검사·타입/안전한 오류 변환·Tx 함수 binding을 둔다.
Create/replay 선택·fingerprint·소유권/Guard·상태 전이·retry/ACK 판단은 해당 Application/Domain/Adapter 책임이다.
조립 package가 모든 계층을 import할 수 있다는 이유로 업무 판단을 옮기지 않는다.

## 책임과 의존 연결 순서

```text
cmd/api 또는 cmd/worker
  → bootstrap: config/logging·pool/Runner·필요 기술 자원·프로세스 수명
      → tradingrecord root: 공개 조립 API
          → 자기 internal/composition: Store/Reader·Application·handler/worker 연결
      → analysis root: Record의 작은 공개 capability를 받아 자기 내부 조립
      → workflow root/Tx bridge: Record/Analysis 공개 capability를 같은 scope로 연결
```

| 위치 | 소유 책임 | 두지 않는 책임 |
|---|---|---|
| cmd | signal·bootstrap 호출·exit | 업무 객체별 직접 생성 |
| bootstrap | 공통 자원 생성/종료·역할별 실행·모듈 간 연결 | 모듈 internal import·업무 SQL/권한 판단 |
| 모듈 root | 공개 Module/Options·작은 조립/binding API | 상세 Store/Service 연결 코드 누적·업무 Use Case 실행 |
| 자기 internal/composition | 자기 내부 객체와 Tx 함수 연결·조립 경계 변환 | root/다른 모듈 내부 참조·업무 의사결정 |
| 각 객체의 New | 자신의 필수 의존성/설정 검증·초기화 | 전역 container 조회·Worker 자동 시작 |

TradingRecord→Analysis 역방향 import/호출은 금지한다. Analysis→Record contract, Workflow→두 contract 방향을 유지한다.
API/Worker는 같은 업무 구현을 사용하면서 자기 역할에 필요한 Adapter만 생성한다. 사용하지 않는 job/manifest를 무조건 요구하지 않는다.

## 목표 폴더와 파일 분리

```text
tradingrecord/
  module.go                    # Module·New·작은 공개 조립 진입점
  contract/
  internal/
    composition/
      owner_admission.go       # 위임·권위 확인과 HTTP 경로 선택
      create_admission.go      # 생성 요청과 authority revision 연결
      list_admission.go        # 목록 요청과 확인된 owner 연결
    domain/
    application/
    port/
    adapter/
```

삭제·정규화·Import·Account/Book 생성과 조회의 조립은 [ADR-0008](../adr/0008-feature-packages-within-a-module.md)의 기능 package가 소유한다.
표시는 목표 소유권이다. 이번에 빈 package/파일을 생성하지 않는다. Analysis에도 실제 조립을 구현할 때 같은 기준을 적용한다.

1. 첫 파일 분리는 **응집된 업무 책임**을 따른다. Account/Book/Import를 기본 단위로 하고 Create/List마다 파일을 만들지 않는다.
2. Reader/Store·서로 다른 Tx 함수는 각각 유지한다. 같은 파일에 생성·조회 조립을 함께 둔다고 저장 계약/트랜잭션을 합치지 않는다.
3. 한 기능의 조립이 커지고 독립된 admission/execution/publication 책임이 확인되면 같은 package의 `import_admission.go`, `import_execution.go`로 나눈다.
4. `account.go`가 생성만 담당하면 생성만 있는 현재 범위를 설명한다. 같은 Account 목록을 이유 없이 `일반 wiring` 밖의 별도 규칙으로 분류하지 않는다.
5. composition 디렉토리에 다시 `account/wiring/create` 같은 계층을 만들지 않는다. 독립 package가 필요하면 [22번](22-package-organization.md)의 의존/공개 API/변환 비용 기준을 검토한다.
6. root 공개 API가 커지면 `account.go`, `book.go`처럼 공개 표면만 분리한다. 모든 코드를 한 module.go에 몰거나 operation별 root wiring을 늘리지 않는다.
7. `composition`이 이미 역할을 표현하므로 내부 파일은 `account.go`를 기본으로 한다. `account_list_wiring.go` 같은 이름을 자동 생성하지 않는다.

위 기준은 `internal/composition`에 남은 기능에 적용한다. [ADR-0008](../adr/0008-feature-packages-within-a-module.md)의 기능 package는 자기 공개 package에서 직접 조립하고
root나 `internal/composition`에 전달 함수를 두지 않는다. 여러 기능을 묶는 HTTP admission 같은 조립은 계속 root와 `internal/composition`이 맡는다.

기존 `ownerquery`는 Account/Book을 함께 다루는 실제 capability와 Tx별 수명 때문에 별도 조립 책임이다. SQL SELECT나 `list`라는 명칭만으로 분리하지 않는다.
파일 수/줄 수는 검토 신호이며 hard limit이 아니다. 큰 거대 파일과 과도한 operation별 파일 분리 모두 피한다.

## root 공개 API와 Go package 경계

`module.go`는 일반 Go 소스 파일명이다. public 식별자와 nested internal, architecture 검사로 공개 범위/의존성을 통제한다.
모듈 외부 bootstrap에는 root 조립 API만 제공하고, Domain/Application/Adapter는 root Module이나 내부 composer를 의존성 탐색기로 받지 않는다.

```text
허용: root → internal/composition → 자기 application/adapter/port/domain
금지: internal/composition → 자기 root 또는 bootstrap
금지: domain/application/port/contract/adapter → internal/composition
금지: 외부 bootstrap → 모듈 internal/composition

기능 package(ADR-0008)
허용: bootstrap·자기 모듈 root·internal/composition → 기능 package → 자기 internal
금지: 기능 package → 자기 모듈 root·internal/composition·bootstrap
금지: 다른 기능·업무 모듈·Workflow → 기능 package
```

Go에서 다른 package의 타입에 메서드를 추가할 수 없으므로 기존 Module 메서드를 단순히 하위 폴더로 이동하지 않는다.
root에 공개 메서드를 남겨 내부의 일반 조립 함수로 위임한다. 내부 함수는 root 타입을 인자로 받지 않는다.
public Options는 root가 소유하고 내부에는 필요한 값/함수를 명시 전달한다. 작은 기존 contract는 직접 재사용하며 동일 DTO/interface를 기계적으로 두 벌 만들지 않는다.
내부 DTO/Domain을 공개 alias로 노출하거나 interface{}·reflection container로 변환 비용을 숨기지 않는다.

Domain/Application의 소비 능력은 기존 Port/함수다. 각 계층용 Module·공통 부모·전체 Use Case를 담는 거대한 Deps/registry를 만들지 않는다.
composition의 export는 부모 root가 호출하기 위한 내부 package API일 수 있다. export 여부 자체가 외부 접근/승인 증거는 아니다.
의존 허용표와 검사 범위는 [10번](10-dependency-rules.md)을 함께 따른다.

## DI 방식과 오류 경계

현재 기본은 일반 생성자·작은 소비자 interface·함수 주입이다. Fx/Dig·Wire generator·reflection DI·전역 service locator를 새로 도입하지 않는다.
`init()`의 자동 등록/DB 연결·Context를 통한 서비스 탐색도 조립 경로로 쓰지 않는다. 이 규칙은 표준 JSON codec 등의 reflection 일반 사용을 금지하는 뜻은 아니다.
다른 DI 도구의 재검토 조건/대안은 ADR-0004에 둔다. 도구 채택 여부와 모듈/업무 경계를 같은 결정으로 묶지 않는다.

필수 의존성/지원 구성 누락은 조립 실패다. permissive authority·가짜 ID·current/default pin을 임의 생성하지 않는다.
module boundary의 기술 오류를 안전한 operation 오류로 변환하는 위치는 composition에 둘 수 있다. Application의 업무 오류 판정이나 외부 HTTP code mapping을 대신하지 않는다.
Domain/Application에는 pgx/pool/Scope를 주입하지 않는다. 조립용 기술 API가 pool/Runner/Scope를 받는 것과 business contract 노출을 구분한다.

## 객체와 Tx 수명

| 대상 | 수명/소유 규칙 |
|---|---|
| pool/HTTP transport/logger | bootstrap이 생성·공유·최종 종료. 모듈이 빌려 쓴 자원을 임의 Close하지 않음 |
| ID generator/immutable provider | 검증한 구성에 따라 프로세스 수명으로 공유 가능. 원 pin/ID 업무 정책 소유자는 별도 |
| Application/handler | 공유 의존성만 보유하면 재사용 가능. 요청 Command/결과·요청 Context/Tx를 field에 누적하지 않음 |
| Command/Result/Aggregate | 요청 또는 업무 처리의 명시 scope. 공유 mutable runtime 상태로 사용하지 않음 |
| Tx-bound Store/Reader/capability | 실제 Tx callback 안에서 새로 binding. 종료된 scope를 보관/재사용하지 않음 |

모든 Service를 singleton으로 만들거나 모든 의존성을 시작 시 생성할 필요는 없다. 기존 `ownerread.Bind(pool, scope)`처럼 Service도 Tx별로 만들 수 있다.
동일한 method set이라도 조회 Reader와 command Store의 권한·오류/Guard 계약은 각각 보존한다.

```text
시작: Application에 run 함수 연결
호출: run → Runner의 실제 Tx 시작 → 같은 scope의 Store 생성
      → callback 동기 실행 → Commit/Rollback → capability 만료
```

Run/Binding 함수는 callback 밖에 pgx.Tx를 보관하지 않는다. 중첩 Runner·pool fallback·callback 내부 비동기 DB 작업은 금지한다.
durable ID/manifest·Storage/Compute 준비는 업무 Tx 밖이다. commit UNKNOWN·취소/panic/cleanup은 [ADR-0001](../adr/0001-transaction-bound-capabilities.md)의 분류/복구를 유지한다.
교차 Workflow도 같은 실제 scope로 각 모듈의 공개 capability를 바인딩한다. Workflow application이 composition이나 상대 Repository를 직접 호출하지 않는다.

## Application의 Tx 흐름 가독성

현재 Account/Book/Import 생성과 Account/Book 목록에 주입하는 Tx 함수 이름은 withTx다.
Execute는 Tx 범위와 Tx 밖 준비를 결정하고, 긴 생성 callback의 세부 접수/replay·저장 검증은 자기 Application의 private helper로 나눈다.
composition은 Runner.Run과 동일 Scope의 Store/Reader를 연결하며 업무 orchestration을 소유하지 않는다.
Runner·Port 서명·SQL·공개 API는 유지했다. [작성 기준](21-coding-conventions.md#application의-tx-이름과-읽기-단위)과
[실제 회귀/미실행](../../engineering/APPLICATION_TX_FLOW_VERIFICATION.md)을 따른다.

## 준비·시작·종료

[ADR-0007](../adr/0007-capability-startup-and-activation.md)이 프로세스 연결의 확정 정책이다. 실제 Main 통합은 같은 설정 입력과
하나의 유한 startup parent에서 자원/필수 기능을 준비한 뒤 listener를 공개한다. 준비 실패는 소유 자원만 역순 정리하고
빌린 pool은 그 소유자에게 남긴다. 모듈 내부 조립/개별 준비 함수의 성공과 전체 startup·운영 수용을 구분한다.
후속 [Main 수명 구현](../../engineering/STARTUP_LIFECYCLE_VERIFICATION.md)은 Settings의 고정 입력과 prepareRuntime의 단일 parent로
health-only pool/handler·context-aware listener bind/공개 전 확인을 연결했다. startup.go의 private open/listen 함수 주입은
실제 I/O와 단계별 장애 시험을 위한 좁은 내부 경계이며 공개 hook/DI registry나 업무 조립 확장점이 아니다.

객체 연결과 자원 I/O 준비·실행 시작을 구분한다. 조립 생성자에서 Worker goroutine을 몰래 시작하거나 migration·동적 전역 등록을 수행하지 않는다.
DB Open·승인 manifest 읽기 같은 I/O는 명시적인 준비 단계에서 deadline/오류/Close 책임을 드러낸다. [ADR-0003](../adr/0003-manifest-backed-import-pins.md)의 provider 준비를 생략하는 뜻은 아니다.
구성 실패 시 이미 만든 자원을 역순으로 정리하며 아직 소유하지 않은 자원은 닫지 않는다.

[Import pin 명시 준비](36-import-bootstrap-preparation.md)의 PrepareImportCreator는 유한 startup parent와 별도 typed pin 설정을 받는다.
pool/Runner는 빌려 쓰고 installer의 파일 자원만 준비 단계에서 닫는다. ID/clock/authority 함수는 실행하지 않고 전달한다.
Main/open에 자동 연결하거나 listener를 시작하는 함수가 아니며, 호출자가 전체 startup budget과 자기 pool의 실패/종료 정리를 소유한다.

정상 종료는 신규 요청/claim admission 중단 → bounded drain·Worker 중단 → handler/goroutine join → pool 등 공유 자원 Close 순서다.
ctx 취소만으로 join을 대체하지 않는다. 기존 ErrUndrained 정책처럼 사용 중 자원을 먼저 닫지 않고 실패를 관측한다.
API/Worker의 start/stop은 bootstrap의 명시 실행 경로가 소유한다. 일반 생성 함수를 호출한 사실만으로 새 route/job을 활성화하지 않는다.

## Platform 분리

| package | 기술 책임 | 맡지 않는 업무 |
|---|---|---|
| database | pool/Tx/executor·자원 수명 | 어떤 Book을 잠글지/발행할지 |
| computehttp | transport·deadline·수신 크기 제한 | normalization/analytics 상태 의미·retry 허용 판단 |
| security | 서명/issuer/audience 검증 기술 | Account/Book 접근 허용 정책 |
| identity | ID 생성 알고리즘 | BookID의 업무 의미·소유권 |
| observability/logging | span/metric/log 기술 | payload 노출 허용 정책의 임의 완화 |

검증한 토큰의 actor는 inbound에서 Command로 변환하며 Application/Domain은 JWT library나 구체 verifier를 의존하지 않는다.
Worker identity를 사용자 JWT 보관으로 대체하지 않는다. Compute 재시도 허용·attempt 의미는 해당 Adapter/Application 정책에 남긴다.
이 책임은 상세 조립의 내부 이동 후에도 유지한다. 생성자는 기본적으로 concrete 타입을 반환하고 내부 capability accessor는 작은 contract 반환을 허용한다.
Module/Deps에 요청 Context·Tx를 장기 보관하거나 mutable runtime을 복사해 공유하지 않는다.

## API와 Worker handle

모듈 root는 내부 handler를 감싼 http.Handler 또는 명시 route 목록, bounded Worker 실행 handle을 필요한 소비자에게 제공할 수 있다.
bootstrap은 각 모듈의 method+path 충돌과 수명을 연결한다. public Core path와 내부 Go path가 같다고 가정하지 않는다.
HTTP/Worker는 같은 Application 규칙을 거치며 Worker가 Repository를 직접 호출하는 우회 경로를 만들지 않는다.
공통 scheduler도 lease/dispatch/ACK 업무 상태를 소유하지 않는다. Workflow의 진행 상태는 기존 업무 모듈에 남긴다.

## 현재 코드와 전환 검증

현재 root는 module.go·owner_admission.go·analytics_revision.go다. internal/composition은 이들의 위임·권위 연결과 revision 조회 조립만 맡는다.
삭제·정규화·Import·조회·생성 조립은 공개 package `tradingrecord/deletion`·`tradingrecord/normalization`·`tradingrecord/importing`·`tradingrecord/ownerread`·`tradingrecord/account`·`tradingrecord/book`에 있다. bootstrap이 직접 호출하며, 요청별 authority revision이 필요한 Account/Book 생성은 internal/composition이 호출한다. 위임·권위 확인과 결합하는 HTTP 생성자는 root의 owner_admission.go와 internal/composition에 남는다.
`workflow/application/deletion`과 package 이름이 같으므로 기록 쪽은 `recorddeletion` alias로 import한다.
기존 생성 Options와 호출을 유지한다. Import pin 값은 공개 importcreate.PinProfile/PinOrigin을 직접 쓴다. Native archive 필드와 필수 ReplayProbeTimeout도 유지한다. 내부 구현 타입을 공개한 것이 아니다.
원래 command Store/Reader·Tx별 binding·ID/권위/pin·오류 분류는 유지하며 도구/route/job·DB를 추가하지 않았다.

직접 import 검사는 root 우회·composition 역참조·adapter→composition 등을 검사한다. 15개 금지/11개 허용 사례와 실제 회귀 결과는 [검증 기록](../../engineering/COMPOSITION_REFACTOR_VERIFICATION.md)에 둔다.
이동을 HTTP/권위/provider·실제 DB 운영 수용 완료로 확대하지 않는다.

[실행 기반](16-runtime-foundation.md)의 cmd→bootstrap·pool/Runner·ServeMux·health/drain은 구현돼 있다.
[단건 ownerquery](17-account-book-owner-queries.md)와 생성/목록 in-process 조립은 존재하며 업무 HTTP route/Worker job은 미연결이다.
역사적 기술 실험은 [Tx-bound 조립](14-transaction-bound-composition.md)·[모듈/Guard 증거](../../engineering/SCOPE_GUARD_SPIKE.md)를 해당 source/수행 범위로 읽는다.
