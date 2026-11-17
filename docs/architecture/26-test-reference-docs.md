# 테스트·표준 예제·문서 상태 규칙

상태: **확정된 Go 개발·리뷰 규약**. 아래 요구사항과 이미 구축한 검증을 구분한다.
[08번](08-enforcement.md)의 정합성 요구와 [현재 구현 상태](../../engineering/IMPLEMENTATION_STATUS.md)를 함께 읽는다.

## 테스트의 기본 형식

표준 testing과 table-driven test/subtest를 기본으로 한다. assertion/mock library를 선제 도입하지 않는다.
test 이름은 Test대상_상황_기대처럼 실패 의도가 드러나게 정하고 Given/When/Then 의미를 코드로 읽을 수
있게 한다. 이름/파일 형식을 맞추려고 중복 테스트나 거대한 공통 BaseTest를 만들지 않는다.
준비 → 실행 → 검증의 의미가 바뀌는 곳은 빈 줄 한 개로 구분하고 각 호출과 오류 검사는 붙인다.
모든 test에 Given/When/Then 주석이나 세 개의 고정 블록을 강제하지 않으며,
table case/복합 fixture도 [21번 줄바꿈 규칙](21-coding-conventions.md#줄바꿈과-의미-단위)을 따른다.

Domain은 `package book_test`처럼 외부 공개 동작 검증을 우선한다. private helper를 직접 확인할 실제
이유가 있으면 같은 package 테스트도 허용한다. validate/field를 테스트 편의만으로 export하지 않는다.
Application도 Use Case의 관측 결과·허용된 outbound 호출을 중심으로 한다. fake/spy는 실제 소비 port의
작은 능력만 구현하고 구현 내부 함수를 그대로 복제하지 않는다.

## 테스트 위치와 package

| 검증 범위 | 기본 위치 |
|---|---|
| Domain/Application unit | 대상 package 옆 `_test.go` |
| Reader/Store 자체 SQL·mapper | 해당 adapter package 옆 `_test.go` |
| 여러 계층·module wiring·DB 원자성/경합 | 업무 모듈 안 `tests/integration/<capability>` |
| 여러 서비스 E2E | integration 저장소 |

현재 CreateAccount의 module/Application/Store/Runner를 함께 사용하는 fixture·저장/경합 검증은
`tradingrecord/tests/integration/accountcreate`에 둔다. 이름만 SQL 테스트라는 이유로 실제 검증 범위를
무시해 쪼개거나 fixture를 복제하지 않는다. unit은 가까이 두고 모든 테스트를 하나의 전역 디렉토리에 모으지 않는다.

같은 디렉토리의 package account_test는 외부 공개 API를 검증하는 테스트 package이며 별도 디렉토리와는 다르다.
다른 디렉토리는 다른 package다. private helper를 시험하려고 runtime API를 공개하지 않는다.
모듈 안에 배치한 통합 테스트도 중첩 internal의 허용 트리 안에 남으며 `go test ./...`로 탐색한다.
JSON/SQL fixture 파일은 testdata, Go helper는 fixture_test.go처럼 실제 테스트 package에 둔다.
testdata의 Go 파일이 일반 테스트로 자동 실행된다고 가정하지 않는다. 테스트용 하위 go.mod는 만들지 않는다.

## 계층별 검증

| 범위 | 실제 검증할 내용 | 검증 대체로 사용하지 않을 것 |
|---|---|---|
| Domain | New/Restore·경계 값·zero/nil·전이·실패 시 상태/이벤트 불변·복사 | getter마다 자동 생성한 기계적 테스트 |
| Application | 권한/상태 실패 시 저장/외부 호출 없음·순서·성공 Result와 commit 경계 | service 메서드를 그대로 복제한 fake |
| PostgreSQL Reader/Store | SQL/Mapper·owner/Guard·CAS·unique·원자 rollback·NULL/precision | mock만의 SQL/잠금 정합성 증명 |
| HTTP | 실제 승인 wire·bounded body·오류/정보 노출·actor/trace/cancel | Domain 객체 marshal 결과를 기대 wire로 재사용 |
| Worker | lease/attempt/generation·재개·duplicate·cancel·join | 단순 timer tick 횟수 |
| Architecture | 금지 import·nested internal·공개 타입·composition 수명 | folder 이름 검사만으로 전체 경계 강제 주장 |

업무 테스트는 context Acceptance ID와 실제 Then을 연결한다. canonical/vector 기대값을 테스트 대상 Go
구현으로 재생성하지 않는다. 순수 unit·실제 DB·HTTP/서비스 E2E·race의 검증 범위를 구분해 보고한다.

## 결정성·동시성·자원

- clock/ID 능력은 예측 가능한 fake로 필요한 경계 값을 검증한다. process의 실제 sleep에 업무 정답을 의존시키지 않는다.
- SQL 경합은 barrier/channel/실제 lock 관측 등 명시적 동기화로 순서를 제어한다. timeout은 hang 방지의 유한 상한이다.
- goroutine의 실패는 channel/결과로 수집하고 시작한 작업을 join한다. 테스트 종료 뒤 handler/worker가 pool을 쓰지 않게 한다.
- t.Parallel은 fixture/state가 독립적일 때만 사용한다. 격리된 DB schema라도 같은 process 설정/clock을 공유하는지 확인한다.
- DB는 loopback refinvest_integration의 기존 안전한 fixture만 사용하며 자기 schema만 정리한다. 사용자 DB reset을 하지 않는다.
- CI의 필수 DB 검증은 DB 누락을 skip해서 성공으로 만들지 않는다. 로컬 skip·socket/loader 실패는 실제 결과로 기록한다.
- retry로 flaky 실패를 숨기지 않는다. race 통과와 DB 의미적 원자성 증명도 구분한다. coverage 숫자만 완료 기준으로 삼지 않는다.

## 표준 구현 예제

현재 ownerquery는 실제 조회 구현의 선례다. 승인된 첫 생성/수정 기능이 생기면 New/Restore·Guard·Store
Insert/Update·오류 변환·Tx/Outbox 테스트를 함께 갖춘 write 선례를 만든다. 인증/DB 인계 gate를 우회해
예제용 production endpoint나 빈 framework를 먼저 생성하지 않는다.

실제 코드의 source link를 우선하고 복제한 예제가 서로 다른 구현으로 발전하지 않게 한다. 별도 완전한
문서 예제를 유지하면 임시 module 또는 test fixture로 추출해 컴파일/관련 회귀를 검증한다. helper/field를
생략한 pseudocode는 그렇게 표시한다. 아직 없는 API/타입/명령을 구현 완료처럼 표현하지 않는다.

현재 Domain 부분 모델의 이전 9개 검사는 로컬 추출 검증이며 CI snippet drift 검사가 아니다. 이후 자동화는
Markdown/source의 단일 기준과 변경 감지·실패 동작을 함께 검증해야 한다. 문서의 설명용 error package
컴파일도 runtime/DB/HTTP 의미 검증을 대신하지 않는다.

## 문서 상태와 우선순위

새 문서·주요 개정은 다음 상태를 명시한다. 기존 날짜별 실험 보고서는 당시 상태를 보존한다.

| 상태 | 의미 |
|---|---|
| 확정 규약/채택 ADR | 향후 구현과 리뷰의 기준, 구현/배포 완료와 구분 |
| 검토 초안/후보 | 정본 채택 전 runtime에 활성화하지 않음 |
| 설명 예제 | 완전 컴파일 block과 pseudocode·생략 범위를 명시 |
| 구현/검증 상태 | 실제 존재하는 코드·실행한 검사·미실행/실패 범위 |

현재 구현 상태의 진입점은 engineering/IMPLEMENTATION_STATUS.md로 모은다. context 정본·Go ADR/
규약이 기준이고 현재 코드는 구현 사실이다. 코드와 규약이 다르면 drift로 기록하며 코드가 있다는 이유로
규약 위반을 자동 승인하지 않는다. 과거 보고서를 현재 완료 근거로 과장하지 않는다.

문서 변경은 링크·상태/정본 충돌·code block·공백을 검사한다. 실제 예제 코드를 바꾸면 필요한 컴파일/
회귀를 수행한다. Go 코드 변경은 format/vet/해당 unit·import 검사, DB 의미 변경은 실제 PostgreSQL,
서비스 연결 변경은 계약 동기화 선행 후 E2E를 수행한다. 빌드/테스트 명령과 결과는 실제 실행한 것만 기록한다.

## 공개 계약·운영 결정의 남은 범위

Go 규약으로 바로 결정할 수 없는 항목은 현재 상태표의 gate로 남긴다. API 오류 code·노출 version/
expectedVersion·nullable field/부분 수정·목록 정렬/cursor, idempotency retention, 실제 migration history/
node ID 운영·운영 budget은 정본/대상 환경과 대조한다. 이 문서에서 새 기본 수치를 만들어 승인하지 않는다.

현재 목록은 PageMetadata의 page(0부터)/size(1..100)/total을 유지하고 cursor로 일괄 교체하지 않는다.
목록 정렬은 안정된 보조 key까지 계약화한다. 큰 Revision reader의 별도 cursor/pin은 해당 조회 계약에
한정한다. 멱등성은 기존 owner+operationId namespace와 semantic target fingerprint를 유지한다.
이 사항의 전파/실행 검증과 실제 snapshot 자동화 구축은 별도 완료 조건이다.

근거: [Go testing](https://pkg.go.dev/testing), [Go 테스트 안내](https://go.dev/doc/tutorial/add-a-test).
