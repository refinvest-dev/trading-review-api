# 의존 방향과 리뷰 기준

## 통제 수단의 구분

exported/unexported는 선언의 package 공개 범위, 중첩 internal은 외부 디렉토리 트리에서의 import를 제한한다.
같은 업무 모듈 내부의 Domain→Adapter 같은 계층 방향은 internal만으로 표현되지 않으므로 아래 규칙과
Architecture Test/CI로 검사한다. 순환 import 검출도 전체 Clean Architecture 규칙의 대체물이 아니다.
module.go는 조립 코드이며 계층 의존성을 선언/강제하는 빌드 설정이 아니다.

## 허용 import

| 출발 | 허용 대상 |
|---|---|
| cmd | bootstrap, 진입에 필요한 표준 라이브러리 |
| bootstrap | 모듈/workflow root composition, 기능 package의 공개 조립 API, public contract, platform, 자원 소유/종료용 SDK handle |
| 모듈 root | 자기 internal/composition, 자기 기능 package, 자기 contract, public 상대 contract(Analysis만 Record), platform·조립 기술. 자기 application/adapter/domain/port 직접 import 금지 |
| 자기 internal/composition | 자기 domain/port/application/adapter/contract·자기 모듈의 기능 package·platform/필요 SDK·허용된 상대 public contract. 자기 root/bootstrap 금지 |
| 기능 package | 자기 `<feature>/internal`, 자기 모듈 contract와 `<module>/internal`의 domain/port/adapter·공유 package, platform/필요 SDK. 모듈 root·composition·bootstrap·다른 기능·옮기지 않은 application 금지 |
| 기능 internal의 각 계층 | 아래 같은 계층의 규칙. `자기`는 자기 기능과 `<module>/internal`을 뜻한다. 자기 공개 package 금지 |
| domain | 표준 순수 라이브러리, 자기 모듈 domain의 비순환 타입 |
| port | 자기 domain, 자기 port의 작은 공용 모델, contract 직접 사용을 선택한 DTO |
| application | 자기 domain/port, 자기 contract, 허용된 상대 contract |
| inbound adapter | 자기 inbound port/domain ID 변환, 필요한 인증/HTTP/관측 기술 |
| outbound adapter | 자기 outbound port/domain/contract, 외부 SDK/platform, 허용된 상대 contract |
| contract | 표준 데이터·context/error 타입, 자기 contract의 비순환 DTO |
| workflow application/port | 자기 port, 두 모듈 public contract |
| workflow adapter | 자기 port와 필요한 기술 |
| platform | 표준/외부 기술 library, platform의 비순환 package |

domain·port·application·contract는 `platform`을 import하지 않는다. 예외는 I/O·상태가 없고 표준 library만 쓰는 세 package다:
`platform/canonicaljson`(RFC 8785 직렬화·hash), `platform/ianazone`(고정 IANA 이름), `platform/strictjson`(정확한 object 읽기).
두 업무 모듈이 같은 hash 규칙을 써야 해서 둔 allowlist이며 Architecture Test가 이 목록과 각 package의 import를 검사한다.

자기 모듈이라는 조건을 생략해 다른 모듈 내부 접근을 허용하지 않는다. contract→platform과
contract→domain은 금지한다. domain의 순수 decimal library 등 추가 의존은 정본 정밀도 필요성과
I/O 부재를 검토한 명시 allowlist로 관리한다. application의 공통 기술 의존은 기본 허용하지 않으며
관측 같은 예외가 필요하면 이유·경로·검사 범위를 문서화한다.

## 반드시 거절할 변경

| 위반 예시 | 문제 | 수정 방향 |
|---|---|---|
| bootstrap→tradingrecord/internal/adapter | 모듈 은닉 우회 | root composition API 사용 |
| analysis/domain→Record contract | 순수 모델이 모듈 협력에 결합 | application/adapter에서 변환 |
| tradingrecord→analysis/contract | 업무 독립성 위반 | Workflow로 조율 이동 |
| application→pgx/sql/http client | 기술 구현 결합 | 소비자 outbound port |
| HTTP handler→Store | 권한/Tx/상태 규칙 우회 | inbound Use Case 호출 |
| platform→ScopeGuard business rule | 기술 계층이 업무 권위 소유 | Record application/domain |
| Record Store→Analysis table | 저장 소유권 위반 | 공개 capability + 같은 Tx |
| contract DTO→내부 Aggregate alias | 내부 타입 유출 | 명시적 projection 복사 |
| 업무 코드→모듈 root Module handle | 모든 기능 접근 가능 | 작은 public contract 주입 |
| domain/application/port/contract/adapter→composition | 조립 의존 역전·내부 객체 탐색 | 소비자 Port/함수 주입 |
| 기능 package→모듈 root/composition/bootstrap | 조립 역참조·순환 | 필요한 의존성을 인자로 전달 |
| 다른 기능·Analysis·Workflow→기능 package | 조립 API가 업무 계약이 됨 | contract 사용 또는 상위에서 함수 주입 |
| composition→자기 root/bootstrap | 순환 import·소유 책임 역전 | root에서 내부 함수에 필요한 의존성만 전달 |

## 리뷰에서 확인할 항목

1. 새 파일의 owner/module/layer와 실제 소비자를 설명할 수 있는가.
2. interface는 필요한 능력만 표현하고 DTO/error 변환의 책임이 하나인가.
3. 외부 contract에 내부 모델/기술 타입이 유출되지 않는가.
4. 조립 순서와 런타임 호출 모두 순환하지 않는가.
5. HTTP/Worker가 같은 application 규칙을 거치는가.
6. Tx 참여와 Guard 재검증이 facade 뒤에 숨겨진 별도 commit으로 깨지지 않는가.
7. package 분리가 테스트 가능성과 업무 응집성을 높이며 빈 계층을 늘리지 않는가.

검사 구현과 음성 fixture 요구는 [검증 문서](08-enforcement.md)를 따른다.
현재 production 직접 import 검사와 금지 import 검출 예시는 [실행 기반](16-runtime-foundation.md)에
정의한다. 전체 간접 graph/build-tag/향후 업무 모듈 검사가 완료된 것은 아니다. bootstrap의 SDK
handle은 pool 생성·보관·종료에 한정하며 SQL/업무 판단이나 business contract의 SDK 노출을 허용하지 않는다.
[Tx 실험](../../engineering/TRANSACTION_SPIKE.md)의 실제 compiler negative fixture도 유지한다.

[ADR-0004](../adr/0004-explicit-module-composition.md)를 현재 tradingrecord 조립에 적용했다. root 우회·내부 root 역참조·composition→bootstrap/다른 구현·adapter→composition의 직접 import 검사와 금지/허용 사례를 추가했다.
[실제 이전/회귀](../../engineering/COMPOSITION_REFACTOR_VERIFICATION.md)는 현재 검사 범위이며 모든 간접 graph/동적 호출을 증명하지 않는다.

[ADR-0008](../adr/0008-feature-packages-within-a-module.md)의 기능 package 규칙은 금지/허용 사례로 검사한다.
기능의 `testsupport`는 실행 코드가 import하면 실패한다.
기능 `internal`의 외부 import는 Go 컴파일러가 거절하며, 같은 모듈의 다른 package가 `deletion/internal`을 import하는 negative fixture로 확인한다.

## Go 인터페이스 허용 범위

inbound adapter는 Use Case 함수 값 또는 자기 소비자 인터페이스를 받을 수 있다. 이 경우에도
application 구체 package import는 허용하지 않는다. 모듈 간 소비자 interface narrowing은 동일
공개 DTO를 쓰고 구조적으로 주입할 수 있으며 변환 없는 wrapper를 강제하지 않는다.
상세 예외와 zero value/오류/동시성 규칙은 [Go 설계](11-go-design.md)를 따른다.

## Port/Adapter 이름과 공통화

Port는 inbound 업무 기능/outbound 소비 능력으로, Adapter는 inbound 입력 기술/outbound 구현 대상으로
나눈다. [22번](22-package-organization.md)의 package 기준은 의존 규칙을 바꾸지 않는다.
[21번](21-coding-conventions.md)의 private validate·Snapshot·함수 주입/명시 합성도 같은 계층 규칙을 따른다.
