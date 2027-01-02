# 구조와 계층

상태: 2단계 구조 기준. context ADR-072의 업무 경계를 구현하는 Go 패키지 설계다.
폴더는 목표 소유권이며 실제 소비자가 생길 때 생성한다. Go package/인터페이스 세부 규칙은
[Go 설계](11-go-design.md)를 따른다. module은 `github.com/refinvest-dev/trading-review-api`,
Go 1.27.3으로 초기화했다. 현재 HTTP runtime은 표준 ServeMux를 쓰며 API/Worker 기반·Runner와
Account/Book ownerquery를 구현했다. 업무 HTTP/Worker job은 미연결이다. 아래는 목표 배치이며 전체가
구현됐다는 뜻은 아니다. 파일/package 분리는 [22번](22-package-organization.md)을 따른다.

## 전체 배치

```text
cmd/
  api/main.go
  worker/main.go
internal/
  bootstrap/{api.go,worker.go,workflows.go}
  modules/
    tradingrecord/
      module.go
      contract/
        revision/                  # published revision projection
        lifecycle/                 # guard, pointers, deletion/reprocessing participation
      internal/
        composition/               # 기능별 상세 조립; root는 공개 API로 위임
        domain/{account,book,importing,ledger,deletion,reprocessing}/
        application/{account,book,importing,normalization,publication,lifecycle}/
        port/inbound/              # 기능별 Use Case + Command/Result
        port/outbound/             # persistence/normalization/storage 등 소비 능력
        adapter/inbound/{http,worker}/
        adapter/outbound/{postgres,compute,identity}/ # storage는 선택한 구현 이름으로 추가
    analysis/
      module.go
      contract/lifecycle/           # workflow가 필요한 취소/purge/staging/publication
      internal/
        composition/               # 실제 조립 구현 시 생성
        domain/{run,result}/
        application/{admission,execution,publication,query,lifecycle}/
        port/inbound/
        port/outbound/             # persistence/analytics/storage 등
        adapter/inbound/{http,worker}/
        adapter/outbound/{postgres,compute,tradingrecord}/ # storage 구현은 실제 선택 후 추가
  workflow/
    module.go                      # 조립 전용, workflow 객체 생성
    application/{deletion,reprocessing}/
    port/{inbound,outbound}/
    adapter/inbound/{http,worker}/
  platform/
    {database,computehttp,config,logging,observability,identity,security}/
api/openapi/                       # context에서 확정된 계약 snapshot
migrations/{platform,tradingrecord,analysis}/
docs/{architecture,context}/        # context 하위는 향후 snapshot, 현재 생성하지 않음
engineering/
```

Workflow module.go는 bootstrap에서 큰 생성자 조립을 반복하지 않도록 한다. 업무 상태·Aggregate·
공개 business contract를 추가하지 않는다. workflow 하위는 module 내부 은닉을 강제하는 중첩
internal이 없으므로 import 검사로 bootstrap→workflow application/adapter 접근을 제한한다.

module.go는 파일명이며 패키지 경계를 만드는 특별한 Go 기능은 아니다. 같은 디렉터리의 공개
Go 식별자는 외부에 노출되므로 root package를 composition API로만 제한한다.
[ADR-0004](../adr/0004-explicit-module-composition.md)에 따라 상세 연결은 자기 internal/composition으로 분리하고 root는 얇게 위임한다.
Account/Book/Import별 파일을 기본으로 하며 현재 tradingrecord의 root/내부 조립은 [이전/회귀 기록](../../engineering/COMPOSITION_REFACTOR_VERIFICATION.md)에 따라 적용했다. 다른 목표 폴더를 모두 생성한 것은 아니다.
중첩 internal은 모듈 외 접근을 제한하지만 같은 모듈 내 계층 역전은 별도 검사해야 한다.

### 모듈 안의 기능 package

[ADR-0008](../adr/0008-feature-packages-within-a-module.md)을 `tradingrecord`의 `deletion`·`normalization`·`importing`·`ownerread`·`account`·`book`과 `analysis`의 `deletion`·`input`에 적용했다. 위 계층별 배치는 옮기지 않은 기능에 계속 적용한다.

```text
tradingrecord/
  deletion/                    # 공개 조립 package. module.go를 두지 않음
    internal/{application,port,adapter}/
  normalization/               # 정규화 Worker tick과 원본 읽기 grant
    internal/{application,port,adapter}/
    testsupport/               # 테스트만 import
  importing/                   # Import 생성·검증·업로드·조회와 pin 공급 조립
    internal/{domain,application,port,adapter}/
    testsupport/               # 테스트만 import
  ownerread/                   # Account·Book 단건과 목록 조회
    internal/{domain,application,port,adapter}/
    testsupport/               # 테스트만 import
  account/                     # Account 생성
    internal/{domain,application,port,adapter}/
    testsupport/               # 테스트만 import
  book/                        # Book 생성
    internal/{domain,application,port,adapter}/
    testsupport/               # 테스트만 import
  internal/                    # 둘 이상의 기능이 쓰는 코드와 admission 조립
    domain/{ident,lifecycle,accountstate,bookstate,versionset,rawartifact,displayname}/  # 공유 값과 순수 규칙
    domain/normalizationrun/   # Import가 만들고 normalization이 읽는 Run 형식
analysis/
  contract/
  deletion/                    # Account·Book·ImportSession 삭제의 Analysis 참여
    internal/adapter/postgres/
  input/                       # 분석 입력 파일과 identity 생성
    internal/{domain,application}/
```

`analysis`에는 지금 root package와 `internal`이 없다. 여러 기능을 묶는 조립이나 둘 이상의 기능이 쓰는 코드가 생길 때 만든다.

기능 package는 업무 모듈이 아니며 같은 Tx·Guard를 공유한다. 이 규칙만으로 폴더를 미리 만들지 않는다.

## 기능 파일 배치 예시

| 변경 | 위치 예시 |
|---|---|
| Account 불변식 | tradingrecord/account/internal/domain/account.go. 저장 상태 검사는 internal/domain/accountstate |
| Book 불변식 | tradingrecord/book/internal/domain/book.go. ID·상태는 internal/domain/ident·lifecycle, 저장 상태 검사는 internal/domain/bookstate |
| Book 생성 Command/Result | tradingrecord/contract/bookcreate/create.go |
| Book 생성 순서 | tradingrecord/book/internal/application/create.go |
| Book Store 계약 | tradingrecord/book/internal/port/book_creation.go |
| Book DB 구현 | tradingrecord/book/internal/adapter/postgres/store.go |
| Book HTTP DTO/handler | tradingrecord/book/internal/adapter/http/bookcreate/ |
| ImportSession 불변식 | tradingrecord/importing/internal/domain/session.go |
| NormalizationRun 생성·저장 형식 | tradingrecord/internal/domain/normalizationrun/ |
| 정규화 결과 검증 규칙·실패 분류 | tradingrecord/normalization/internal/domain/ |
| 정규화 결과 수신/발행 순서 | tradingrecord/normalization/internal/application/ |
| 분석 결과 저장 | analysis/internal/adapter/outbound/postgres/result/ |
| 모듈별 ACK 저장 | 각 모듈 internal/adapter/outbound/postgres/ackoutbox/ |
| ACK 전송 순서 | 각 모듈 application/execution 또는 normalization의 실제 담당 Use Case |
| 재처리 조율 | workflow/application/reprocessing/ |

Use Case마다 반드시 한 디렉터리를 만들지 않는다. account/book 등 업무 응집성을 유지하면서
실제 충돌·크기·소유 책임에 따라 분리한다. sql.go/model.go 같은 기술 파일은 persistence 능력
안에 둔다. 전역 repository/model/dto/service 폴더는 만들지 않는다.

## 계층 책임

| 위치 | 소유 책임 | 입력/출력 |
|---|---|---|
| domain | Aggregate/Entity/VO/상태 전이 | 자기 업무 타입·오류 |
| port/inbound | Use Case 경계·필요한 인터페이스/함수 계약 | Command/Query/Result |
| port/outbound | 소비자가 요구하는 I/O 능력 | domain 또는 명시된 port projection |
| application | 인증 actor 기반 권한·순서·Tx 경계 | inbound 구현, outbound 호출 |
| adapter/inbound | HTTP/Worker 입력 변환 | wire DTO/tick → Command |
| adapter/outbound | DB/Compute/Storage 변환 | port 모델 ↔ 외부 모델 |
| contract | 다른 업무 모듈이 소비하는 최소 능력 | 내부 타입 없는 DTO/오류 |
| module.go 등 모듈 root | 공개 조립 API·Options·작은 capability 제공, 내부 조립 위임 | composition deps/runtime handle |
| 자기 internal/composition | 자기 Application/Adapter·Tx 함수의 구체 연결 | 명시 의존성·작은 capability; 업무 판단 없음 |
| bootstrap | 공통 자원 생성, 모듈 연결·수명 | API/Worker 실행 환경 |
| platform | 공통 기술 실행 | DB/HTTP transport/security/logging |

Domain은 context.Context도 기본적으로 받지 않는다. 순수 상태 전이에 요청 수명·서비스 인증을
주입하지 않는다. Application은 port/domain, 필요 시 허용된 다른 모듈 contract를 사용한다.
Adapter는 application 구현 패키지를 import하지 않고 주입받은 port/함수 또는 소비자 인터페이스를 호출/구현한다.
도메인 ID/오류가 port에서 공유되는 것은 자기 모듈 내부에 한정한다.

## 생성 범위와 보류

기반 단계는 실행에 필요한 cmd/bootstrap/config/logging/DB만 만든다. 업무 vertical slice가
시작될 때 domain/port/application/adapter를 함께 추가한다. persistence/identity 같은 placeholder
패키지나 공통 BaseAggregate/BaseRepository를 미리 생성하지 않는다.
Tx 전달은 [ADR-0001](../adr/0001-transaction-bound-capabilities.md)의 Tx-bound capability를 따른다.
현재 실제 Reader의 persistence 경로는 보존하며 postgres로의 코드 이동은 별도 검증 작업이다.

Go interface는 실제 소비가 확인된 경계에만 둔다. inbound 인터페이스·함수 주입 대안과
모듈 contract 예외는 Go 설계를 따른다. 레이어별 빈 package를 생성할 근거로 위 표를 사용하지 않는다.
