# Package와 파일 분리 기준

상태: 신규 코드와 점진적 정리에 적용하는 Go 구조 기준. 실제 package/import 변경은 영향 검사와 함께
별도 작업한다. [01번](01-structure.md)은 목표 배치, 이 문서는 분리 판단과 파일 규칙을 설명한다.

## 깊이·크기의 기본 기준

업무 모듈 → 계층 → 응집된 기능을 기본으로 한다. [ADR-0008](../adr/0008-feature-packages-within-a-module.md)이 적용된 기능은 업무 모듈 → 기능 → 계층 순서로 둔다.
현재 적용 대상은 `tradingrecord/deletion` 시범뿐이며 다른 기능을 임의로 옮기지 않는다.
계층 아래에는 기능 package 하나를 우선 두며
`application/account/create/service`처럼 operation/타입마다 디렉토리를 덧붙이지 않는다.
같은 업무 대상의 유스케이스는 하나의 Application package에 모으고, 생성·단건 조회·목록 조회는 `create.go`, `get.go`, `list.go`로 구분한다. 현재 Account와 Book에 이 기준을 적용한다.
삭제 접수처럼 별도의 요청 상태와 receipt를 다루는 흐름은 `deletion/internal/application/bookdeletion`처럼 자체 package에 둔다. 여러 모듈이 참여하는 삭제 조율은 `workflow/application/deletion`이 맡는다.
여러 조회에서 재사용하는 owner ID 해석과 접근 오류 매핑은 Application 전용 `internal/ownerread`에 둔다.
추가 하위 package는 독립된 책임·의존성·필요한 공개 API가 확인됐을 때 아래 분리 기준으로 결정한다.

필요한 중첩 internal·adapter의 방향/기술 경계는 유지한다. 깊이 자체를 줄이려고 다른 계층을 합치거나
private 선언을 공개하지 않는다. 파일 수는 검토 신호이며 아래 10~15개 예시를 hard limit으로 사용하지 않는다.

## 분리 순서

**업무 모듈 → 계층 → 해당 계층의 응집된 책임 → 필요한 파일** 순서로 나눈다. Go에서는 directory가
package 경계이므로 단순 탐색용 하위 폴더를 추가해도 접근성·import API·cycle이 바뀐다. 같은 package
안의 private field와 helper는 어느 파일에서든 공유된다. 파일 분리는 은닉 경계가 아니다.

| 계층 | package 분리 축 | 예 |
|---|---|---|
| domain | Aggregate 또는 독립된 불변식·모델 | account, book, importing, ledger |
| application | 응집된 업무 기능 | book, normalization, publication, lifecycle/deletion |
| inbound port | 제공하는 업무 기능 | book, importing |
| outbound port | 소비하는 능력·역할 | persistence, normalization, storage |
| inbound adapter | 입력 기술/실행 진입점→필요한 기능 | http/book, worker/normalization |
| outbound adapter | 구체 구현 기술/연동 대상→필요한 기능 | postgres/book, postgres/publication, compute, s3 |
| contract | 다른 모듈이 실제 소비하는 작은 capability | ownerquery, revision, lifecycle |
| platform | 업무 의미 없는 기술 책임 | database, computehttp, httpserver, config |
| 자기 internal/composition | 응집된 업무 기능의 내부 조립 | create_admission.go, list_admission.go; 계층/operation마다 package 생성 없음 |

`persistence`, `storage`는 역할이다. Port에는 필요한 능력을, Adapter에는 postgres/s3처럼 구현 대상을
표현한다. compute/tradingrecord 같은 외부 시스템·모듈 경계 이름도 적절하다. worker는 실행 입력의 역할을
나타낸다. 모든 directory를 vendor 제품명으로만 통일할 필요는 없다.

계층별 배치 예(기능 package로 옮긴 코드는 같은 이름을 `<feature>/internal/` 아래에 둔다):

```text
tradingrecord/internal/
  domain/book/
    book.go                    # 상태·New/Restore·주요 공개 표면
    name.go                    # 실제 독립 검증이 있는 VO
    lifecycle.go               # 수명 전이 커질 때 같은 package의 파일
    events.go                  # 실제 소비하는 이벤트가 있을 때
    book_test.go
    lifecycle_test.go
  application/book/
    create.go
    get.go
    list.go
    create_test.go
  port/inbound/book/
    create.go                  # Command/Result/필요한 함수 계약
    get.go
  port/outbound/persistence/
    book_store.go              # 변경용 LoadByID/Insert/Update 등 필요한 능력
    book_reader.go             # 실제 Book query 소비자가 생길 때
    owner_reader.go            # 현재 구현한 owner projection
  adapter/inbound/http/book/
    handler.go
    create.go
    get.go
    request.go
    response.go
  adapter/outbound/postgres/book/
    reader.go                  # 조회 projection
    store.go                   # 변경용 Aggregate 복원/저장
    row.go
    mapper.go
    queries.go
    store_test.go
```

표는 분리 후보이며 빈 파일을 모두 만들지 않는다. 작은 모델의 New/Restore/validate/getter는 book.go에
함께 두어도 된다. book에는 domain 모델, application에는 기능이 중심이므로 두 계층을 같은 파일 목록으로
맞추지 않는다. mutable ImportSession 하위 모델은 importing package에 함께 둘 수 있다. DB table마다
Aggregate/package를 만들거나 normalization_run을 독립 모듈로 승격하지 않는다.

## 파일을 나눌 때

먼저 같은 package에서 책임별 파일로 나눈다. 서로 관련된 선언·메서드·상수가 모이게 하고 파일 이름이
질문에 답하도록 한다. lifecycle.go, publication.go, mapper.go처럼 실제 책임이 있으면 사용한다.
전역 models.go/helpers.go/types.go에 무관한 개념을 모으지 않는다. 짧은 package에서 types.go 같은
이름 자체를 금지하지는 않지만 중심 책임을 구체적으로 이름 붙일 수 있는지 먼저 확인한다.

타입마다 무조건 한 파일, 메서드마다 한 파일, constructor/validator/getter마다 한 package는 만들지
않는다. class-per-file 관례를 Go에 그대로 옮기지 않는다. 연관된 작은 오류·private row/helper는 사용
위치에 함께 두고, 다른 기능도 실제 공유하며 찾기 어려워질 때 errors.go/row.go 등으로 분리한다.
unit/adapter 자체 테스트는 대상 가까이 `_test.go`로 둔다. 여러 계층을 연결하는 검증은 업무 모듈 안의
`tests/integration/<capability>`에 모은다. 데이터 fixture는 testdata, Go fixture/helper 코드는 해당 테스트
package의 fixture_test.go에 둔다. [테스트 배치](26-test-reference-docs.md)를 따른다.

## 하위 package로 나눌 때

다음 검토를 통과할 때 실제 package로 분리한다.

1. 하나의 명확한 이름으로 책임을 설명할 수 있고, 같이 변경되는 코드끼리 모이는가.
2. 소비자가 필요한 작은 공개 API가 있고 구현 세부를 숨길 실익이 있는가.
3. 의존성이 분리되는가. 예: HTTP codec과 SQL mapper, 서로 독립된 admission과 publication.
4. 불필요하게 field/helper를 exported로 바꾸거나 양방향 import를 만들지 않는가.
5. package 간 DTO 왕복·alias·변환 없는 wrapper가 파일 탐색 이익보다 커지지 않는가.

파일 수/줄 수는 **리뷰를 시작할 신호**로만 쓴다. 예를 들어 non-test 파일이 10~15개 또는 한 파일이
300~500줄을 넘어가며 무관한 책임이 보이면 검토한다. 이는 Go 표준/CI hard limit/무조건 분리 조건이
아니다. 20개의 응집된 작은 파일이 3개의 무관한 대형 파일보다 나을 수 있다. 장문 SQL/generated code는
별도로 보고 testdata/generated를 업무 package 크기 판단에 섞지 않는다.

분리하려면 private Aggregate field를 getter/setter로 전부 공개해야 하는 경우 같은 package의 파일
분리를 우선한다. 다른 계층의 파일을 같은 package로 합쳐 cycle을 숨기지 않는다. 반복되는 pure type의
leaf package는 실제 cycle 원인을 검토한 뒤 도입한다. common/util/shared로 cycle을 밀어내지 않는다.

## Naming·depth·Port와 Adapter 대응

- 파일은 create.go·store.go처럼 package 안의 책임을 표현한다. 관련 Command/Result/오류마다 파일을 강제하지 않는다.
- [ADR-0004](../adr/0004-explicit-module-composition.md)에 따라 module.go/root는 공개 조립 API, 자기 internal/composition은 상세 연결을 담당한다. 계층마다 Module을 만들지 않는다.
- [ADR-0008](../adr/0008-feature-packages-within-a-module.md)의 기능 package는 root와 composition을 거치지 않고 자기 공개 package에서 조립한다. `module.go`는 업무 모듈 root에만 둔다.
- composition 파일은 응집된 책임별로 묶고 대상과 동작의 조합마다 나누지 않는다. 별도 책임이 커질 때 import_admission.go·import_execution.go로 분리한다.
- root 공개 표면이 커지면 account.go·book.go로 나눌 수 있지만 상세 wiring은 내부에 둔다. 단일 거대 module.go·operation별 root wiring은 강제하지 않는다.
- package는 짧은 소문자 단어를 쓴다. 모듈 공용 domain은 domain/account의 account.Account처럼, 기능 안의 domain은 book/internal/domain의 domain.Book처럼 읽는다.
- 다른 계층의 book package를 같이 import하면 domainbook/bookapp/bookhttp 등 필요한 alias로 구분한다.
- port/outbound/persistence/book_store.go가 커지면 소비 capability에 따라 persistence/book 같은
  package를 검토한다. role 폴더 안의 수십 개 무관한 Store를 그대로 유지하는 것도 피한다.
- `adapter/outbound/persistence/postgres/book`은 기본적으로 `adapter/outbound/postgres/book`으로 줄인다.
  현재 사용하는 단일 DB에 기술 단계까지 중복해 넣지 않는다.
- S3-compatible API 하나로 AWS/MinIO를 지원하면 실제 구현 차이가 없는 adapter를 둘로 복제하지 않는다.
- 별도 HTTP Router/SDK가 필요한 독립 구현이 생길 때 추가 package를 만든다. 미래 mysql/s3/localstorage를
  선제 생성하지 않는다. Storage 제품이 미정이면 s3를 선택 완료처럼 기록하지 않는다.

## Reader/Store의 파일 배치

조회/변경 계약은 [23번](23-reader-store-contracts.md)을 따른다. Reader와 Store를 파일/작은 interface로
분리하되 read/write 하위 directory·별도 DB를 강제하지 않는다. 같은 기능의 순수 row mapping은 공유할
수 있다. package를 나누는 이유는 독립 책임/API/의존성이지 SQL SELECT 유무가 아니다.

## 현재 코드와 적용 범위

현재 Account/Book 생성의 PostgreSQL 구현은 `account/internal/adapter/postgres`와 `book/internal/adapter/postgres`, 조회는 `ownerread/internal/adapter/postgres`다. 둘 이상의 기능이 쓰는 구현은 `adapter/outbound/postgres/<대상>`에 둔다.
Port는 저장 능력을 정의한다. 생성은 `account`와 `book`이 각자의 Store와 Application을 연결한다. 단건 `Queries`와 목록은 `ownerread`가 Reader와 각 Application을 연결한다.
`tests/integration/accountcreate`의 기존 교차 계층 검증 위치는 유지한다. [정책 적용/회귀](../../engineering/COMPOSITION_REFACTOR_VERIFICATION.md)에서 이동 범위를 확인한다.
기존 ownerquery도 PostgreSQL 구현이며 별도 저장 방식이어서 persistence 경로를 사용했던 것은 아니다.
현재 코드 상대 링크는 새 경로로 연결한다. 과거 고정 commit permalink와 실행 결과는 당시 증거로 보존한다.
검증 범위는 [CreateAccount 기록](../../engineering/ACCOUNT_CREATION_VERIFICATION.md#구조-리팩터링-회귀-검증)을 따른다.

API/Worker runtime과 service module은 하나의 go.mod를 공유한다. package 분리를 위해 하위 go.mod나
새 배포 단위를 만들지 않는다. 실제 사용자가 없는 공개 contract·helper package를 추가하지 않는다.

공식 근거: [Package names](https://go.dev/blog/package-names),
[Module layout](https://go.dev/doc/modules/layout). 수치와 역할별 배치는 이 프로젝트의 리뷰 기준이다.
