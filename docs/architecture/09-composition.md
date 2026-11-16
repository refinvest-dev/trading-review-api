# 모듈 조립과 실행 경계

## 의존 연결 순서

```text
cmd/api 또는 cmd/worker
  → bootstrap
      → platform 공통 자원
      → tradingrecord.New(...)
      → analysis.New(..., Record의 작은 공개 capability들)
      → workflow.New(..., Record/Analysis 공개 capability들)
```

TradingRecord→Analysis의 역방향 import와 호출은 금지한다. callback 등록으로 역호출을 숨기지 않는다.
Analysis→Record contract, Workflow→두 contract 방향만 허용한다. 모듈에서 bootstrap을 import하지 않는다.
API/Worker 프로세스는 같은 업무 구현을 사용하지만 각자 시작에 필요한 adapter만 생성한다.

## module.go와 접근·의존성 통제

`module.go`는 특별한 빌드 파일이 아니라 모듈 root package의 일반 Go 소스다. 의존성을 연결하는 공개
조립 API를 두는 관례이며 `account_wiring.go`처럼 응집된 기능별 파일로 나눌 수 있다. 파일 이름을 바꿔도
같은 package의 코드는 같은 역할을 한다. 계층마다 Module 객체나 module.go를 생성하지 않는다.

중첩 internal로 내부 구현을 숨겼으므로 bootstrap이 사용할 공개 조립 API는 모듈 쪽에 필요하다.
그 안에서 Store·Tx 함수·Application을 조립하고 필요한 함수/작은 capability만 반환한다.
Application이 root Module handle을 받아 의존성을 찾거나 adapter를 직접 생성하지 않는다.

| 수단 | 통제 범위 |
|---|---|
| exported/unexported | package 밖에서 사용할 선언 |
| 중첩 internal | 부모 디렉토리 트리 밖에서 내부 package를 import하는 것 |
| Architecture Test/CI | Domain→Adapter 등 금지된 계층/모듈 의존 |
| module.go·wiring | 객체 생성·연결. 위 접근/import 제한을 자동 강제하지 않음 |
| go.mod | 서비스의 Go module·외부 의존성. 업무 계층별 의존 허용 목록이 아님 |

현재 직접 import 검사의 범위와 잔여 조건은 [의존 규칙](10-dependency-rules.md)을 따른다.
공통 자원 생성/종료는 bootstrap, 업무 내부 조립은 module root, 각 객체의 검증/초기화는 New가 맡는다.

## 생성자·의존성 주입

- 생성자는 설정 검증과 객체 연결을 수행하고 Worker goroutine을 자동 시작하지 않는다.
- pool/HTTP transport/logger는 bootstrap이 생성하고 종료 책임을 가진다.
- 모듈 root의 module.go·기능별 wiring이 자기 내부 Store/Use Case/handler를 생성한다. 상대 capability만 business dependency로 받는다.
- 공개 Deps는 외부에서 지정 가능한 타입만 사용한다. 내부 구체 타입을 인자로 요구하지 않는다.
- Deps를 전역 service locator로 사용하지 않는다. 각 Use Case에는 필요한 능력만 주입한다.
- composition에 pool 같은 기술 타입을 전달하는 것과 application port에 pgx를 노출하는 것을 구분한다.
- reflection 기반 DI 컨테이너나 init 부수효과는 도입하지 않는다.

## API handle

모듈 root는 내부 handler를 감싼 http.Handler 또는 명시적인 route 목록을 composition에 제공한다.
최종 router 선택은 구현 시 결정한다. 여러 모듈을 단순 prefix mount하면 workflow/모듈 간 리소스
경로가 겹칠 수 있으므로 method+path의 소유권을 bootstrap에서 한 번 검증한다.
공개 Core path와 내부 Go path가 같다고 가정하지 않고 context의 신규 계약으로 확정한다.
health/readiness/metrics는 runtime 기술 endpoint이며 모듈 business contract가 아니다.

## Worker handle

공개 Worker 실행 handle은 bounded lifecycle과 오류 반환을 제공한다. 어떤 tick을 호출할지는
Worker adapter가 결정하고 실제 상태 변경은 application을 거친다. bootstrap은 내부 poll service를
직접 실행하지 않는다. Workflow Worker는 모듈 공개 lifecycle capability를 사용한다.
공통 scheduler를 도입하더라도 lease/dispatch/ACK의 업무 상태는 각 모듈이 소유한다.

종료 순서: 신규 요청/claim 중단 → 제한된 drain → worker/HTTP 종료 → 공통 자원 종료.
시작 중 일부 구성 실패 시 이미 연 자원을 역순으로 정리한다. API 설정 검증이 사용하지 않는
Worker의 모든 외부 의존을 요구하지 않도록 실행 역할별 필수 설정을 구분한다.

## Platform 분리

| package | 기술 책임 | 맡지 않는 업무 |
|---|---|---|
| database | pool/Tx/executor·자원 수명 | 어떤 Book을 잠글지/발행할지 |
| computehttp | transport·deadline·응답 크기 제한 도구 | normalization/analytics 상태 의미·retry 허용 판단 |
| security | 서명/issuer/audience 검증·기술적 검증 결과 | Account/Book 접근 허용 |
| identity | ID 생성 알고리즘 | BookID의 의미·소유권 |
| observability/logging | span/metric/log 도구 | payload 노출 허용 정책의 임의 완화 |

토큰 검증 결과는 inbound에서 자기 Command actor로 변환한다. application/domain이 JWT library나
platform/security의 구체 타입에 결합하지 않는다. worker identity는 사용자 JWT를 저장해 대체하지 않는다.
Compute transport의 네트워크 재시도는 멱등성/attempt 의미를 아는 adapter/application 정책으로 제한한다.

## Go 수명 규칙

생성자는 기본적으로 concrete *Module을 반환하고 내부 capability accessor만 공개 contract로
제한할 수 있다. *Interface/typed nil 의존성을 전달하지 않는다. Module/Deps를 복사해 mutable
runtime을 공유하거나 request Context를 필드에 저장하지 않는다.
프로세스 shutdown은 cancel만 호출하는 것으로 완료하지 않고 goroutine join 뒤 pool을 닫는다.
핸들러가 실제 요청을 받기 전에 필수 dependency·route 충돌을 검증한다.

## Tx별 모듈 binding 후보

[Tx-bound 조립](14-transaction-bound-composition.md)은 root의 Bind가 같은 scope로 자기
Store/Service를 만들고 Workflow에는 작업별 작은 capability만 넘기는 후보를 구체화한다.
[실험](../../engineering/SCOPE_GUARD_SPIKE.md)에서 nested internal 은닉·공개 constructor 소비·
교차 rollback을 확인했다. 이후 [ADR-0001](../adr/0001-transaction-bound-capabilities.md)로
방향·수명·복구 규칙을 채택했으며 production binding API/관측 설정과 환경 검증은 포팅 단계다.

## 현재 runtime 구현

[실행 기반](16-runtime-foundation.md)은 cmd→bootstrap→platform과 자원 수명을 구현했다. bootstrap이
pool handle을 보관하며 database가 기술 SQL을 실행한다. HTTP는 표준 ServeMux를 사용한다.
[17번](17-account-book-owner-queries.md)의 실제 module.New/Bind와 in-process ownerquery도 존재한다.
업무 HTTP route/Worker job은 미연결이다. API DB readiness와 Worker standby의 의미,
drain/join deadline 및 fatal ErrUndrained 경계는 16번 문서를 따른다.
