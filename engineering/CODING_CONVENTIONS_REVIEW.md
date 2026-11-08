# 계층별 작성 규칙·예제 상세 리뷰

대상: AGENTS/ARCHITECTURE와 01/02/07/09/10/11/14번 문서, 실제 ownerquery/module/bootstrap/Runner,
context ADR-072/Domain/TradingReview persistence/API·Core OpenAPI Book schema. 언어 근거는 공식 Go 문서다.
이 작업은 Go 코드 작성 기준과 설명 예제를 보완하며 제품 계약/DB/runtime/운영 키를 변경하지 않는다.

## 발견과 결정

| ID | 발견/위험 | 보완 |
|---|---|---|
| C01 | NewBook와 CreateBook가 혼용되고 생성/복원 코드가 생략됨 | 객체 New / 업무 Create / 복원 Restore 구분, 21번과 Domain 예제 |
| C02 | private validate·zero value·복원·저장 검증 위치가 추상적 | 경계별 필수/조건부 검증·Snapshot/VO·실패 시 원 상태 보존 구체화 |
| C03 | getter/setter/참조 복사 규칙을 실제 코드로 확인하기 어려움 | 값 getter·업무 전이·copy ownership·이벤트 반환/clear 예제 |
| C04 | Kotlin BaseAggregate 복제가 Go embedding·이벤트 발행 보장으로 오해될 수 있음 | 상속/승격 차이·private 필드 합성·공통 타입 도입 행렬·Outbox/UNKNOWN 규칙 |
| C05 | 파일 증가를 막을 수 있는 package/file 분리 기준이 부족 | 책임별 파일·독립 API/의존성 기준·수치는 리뷰 신호로만 사용 |
| C06 | Adapter의 역할명과 기술명이 혼재 | 역할별 Port/구현 대상별 Adapter 기준, 기존 actual path는 보존 |
| C07 | 초기 문서가 runtime/Module을 미구현이라고 단정하고 Tx 선택 이전 문구가 남음 | 01/09/11의 현재 상태를 실제 Runner/ownerquery로 갱신 |

## 모든 계층에 대한 공통화 판단

공통 부모/interface를 통해 형식을 강제하는 방식보다 의미 있는 계약·constructor·경계 validation·실제
테스트를 기본으로 한다. Domain event helper는 반복과 소비가 있을 때 private 합성하고, 공통 middleware/
error writer/transport/Runner는 기술 책임만 공유한다. BaseService/Repository/Controller/Worker·범용
SetStatus·모든 Use Case interface 생성은 채택하지 않는다. 21번 행렬에서 계층별 조건과 예외를 정의했다.

## 실제 코드에 대한 영향 판단

- 현재 Book.Scope/access policy는 read projection이다. New/Restore/event를 모두 추가할 대상이 아니다.
- ownerquery service/reader의 단순 New는 내부 composition용이다. 실제 module.New가 pool을 검증하고
  bootstrap은 Runner를 확인하며 Scope의 nil/expired/foreign 검사는 실행 경계가 담당한다. New가 error를
  반환하는지 여부를 일괄 강제하지 않는다. 임의 typed nil이 안전하다고 가정하지 않는다.
- 향후 Write Aggregate/Store 구현 시 validate/Restore/failed transition/CAS/outbox 검증을 추가한다.
  아직 없는 write API를 이번 예제만으로 생성하지 않는다.
- 현재 persistence/ownerquery path는 유지한다. postgres로 이동할 때 module import·architecture 검사를
  함께 수정한다. Archive/Member auth/ACK DRAFT·baseline NO_GO는 그대로다.
- 사용자가 만든 .env/.env.example/.gitignore 변경을 보존하며 이번 문서 커밋에는 포함하지 않는다.

## Validation

- Go 1.27.3 / Windows / CGO_ENABLED=0: Domain Markdown의 완전한 Go block을 임시 독립 module로
  추출하고 gofmt·go vet ./...·go test -count=1 -json ./... 실행. 9개 test 통과, skip/fail 0.
  테스트는 예제의 New/Restore/invalid state/failed mutation/copy/event 계약을 검증하며 DB를 쓰지 않았다.
- 테스트 파일과 추출 helper는 로컬 검증용이다. 이 9개 검사가 repository CI에 자동 연결됐다는 뜻은 아니다.
- 문서 52개·상대 링크 268개·fence/공백·변경 scope·git diff --check 검사. 사용자 .env 관련 파일 byte 보존 확인.
- product Go 파일·go.mod/go.sum·migrations·context 정본·기존 runtime 검사 명령을 변경하지 않았다.
  전체 PostgreSQL/race·E2E는 이 문서 작업의 로컬 검증에서 재실행하지 않았다. PR의 기존 CI 결과는 별도 확인한다.

문서의 Domain 부분 모델 컴파일과 순수 상태 검증은 실제 SQL·Guard·
Core→Go HTTP·Outbox·이벤트 전달을 검증한 것이 아니다. Application/Adapter pseudocode는 실행 코드가 아니다.
문서 변경만으로 production 전체 테스트/E2E/race 완료를 새로 주장하지 않는다.

## Reader/Store 후속 합의 반영

23번 문서와 관련 진입점/예제를 추가·정리했다. 당시의 9개 Domain 예제 검증과 현재의 문서 검사 결과는
별개다. 이번에는 Domain fenced Go 코드와 product Go를 수정하지 않았으며 로컬 전체 테스트는 재실행하지 않았다.

| 논의 | 반영 위치 |
|---|---|
| inbound/outbound·Port 능력/Adapter 구현 대상 | 01·10·22번, AGENTS |
| New/Create/Restore·validate·getter/업무 전이·공통화 | 21번과 Domain recipes, 기존 기준 유지 |
| 파일/package 분리·공통 Base 계열/이벤트 합성 | 21·22번, 기존 기준 유지 |
| Reader/Store·command Aggregate 로드·projection | 12·23번과 Application recipes |
| Insert/Update·CAS·Aggregate 여러 row/batch | 23번과 Application/Domain recipes 저장 설명 |
| LoadByID/GetByID/List·ByName 유일성·부재/오류 | 23번, agent/recipe 안내 |
| .env 우선순위·검증·Git 제외/example·현재 loader 부재 | 16번, 파일 변경은 사용자 작업으로 보존 |

문서 53개·상대 링크 280개·fence/공백·git diff --check·합의된 명명과 변경 scope 검사를 통과했다.
사용자 .gitignore/.env.example byte와 Domain 예제 Go block 보존을 확인했다. Application/Adapter 단편은
pseudocode이므로 실제 DB/HTTP 검증으로 주장하지 않는다. 로컬 전체 PostgreSQL/race·E2E는 미실행이며
PR의 기존 CI 결과는 별도 확인한다. API·DDL·DB migration·인증/ACK 초안은 변경하지 않는다.
