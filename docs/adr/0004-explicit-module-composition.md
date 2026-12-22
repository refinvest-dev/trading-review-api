# ADR-0004 — 명시적 DI와 모듈별 조립 경계

상태: **채택(2026-11-20)**. 기업 공개 사례와 현재 wiring을 재검토하고 조립 정책을 확정하라는 사용자 요청에 따른다.
Go 기술 결정이며 Context 제품 정책·wire·DB 소유권은 변경하지 않는다. 정책 채택 당시에는 문서만 반영했고 후속 [기존 조립 이전/회귀](../../engineering/COMPOSITION_REFACTOR_VERIFICATION.md)에서 현재 tradingrecord에 적용했다.
상세 규칙은 [모듈 조립](../architecture/09-composition.md), 파일 기준은 [package 구성](../architecture/22-package-organization.md), 현재 사실은 [검토 기록](../../engineering/COMPOSITION_POLICY_REVIEW.md)을 따른다.

후속 [ADR-0008](0008-feature-packages-within-a-module.md)은 업무 모듈 안의 기능 package에 한해 조립 위치(결정 2·3·7)를 넓힌다. 나머지 결정은 유지한다.

## 문제

채택 전 tradingrecord root의 `account_wiring.go`는 Account 전체가 아니라 생성만 조립하고, 목록은 `account_list_wiring.go`에 있다.
Book도 같은 형태다. 기능별/operation별 파일 기준이 섞여 있어 기능 추가마다 root에 조립 파일이 누적될 수 있다.
`module.go`의 공개 진입점과 상세 Store/Application 생성 코드의 역할도 구별하기 어렵다.

해결할 대상은 조립 책임과 파일 탐색 기준이다. Use Case·Reader/Store·동일 Tx 경계를 합치거나 DI 프레임워크를 도입할 필요를 뜻하지 않는다.

## 결정

1. **명시적 생성자·함수 주입**을 기본으로 유지한다. 수동 조립도 DI다. 현재 Fx/Dig·Wire·reflection DI·전역 service locator는 도입하지 않는다.
2. 서버 공통 자원의 생성·시작·종료는 bootstrap이 소유한다. 업무 모듈의 공개 조립 진입점은 root, 상세 연결은 자기 `internal/composition`에 둔다.
3. root는 외부에서 사용할 `Module`·Options·생성/binding 함수·작은 capability 반환을 담당한다. 업무 코드에 Module 전체나 provider lookup을 주입하지 않는다.
4. `internal/composition`은 자기 Application/Adapter·Tx 함수·명시 변환을 연결한다. 업무 순서/권한/Guard/멱등 판단은 Application/Domain/해당 Adapter에 남긴다.
5. 파일은 **응집된 업무 책임**을 기본 단위로 한다. Account 생성·목록은 먼저 `composition/account.go`, Book은 `book.go`에 둔다(이후 이전은 [ADR-0008](0008-feature-packages-within-a-module.md)). Create/List/Get마다 파일/package를 자동 생성하지 않는다.
6. 한 기능에 독립 조립 책임이 커지면 같은 package에서 `import_admission.go`, `import_execution.go`처럼 나눈다. 명확한 차이가 없는 `일반 wiring`/`list wiring` 이분법은 사용하지 않는다.
7. root → 자기 composition → 자기 Application/Adapter 방향만 허용한다. composition이 자기 root나 bootstrap을 import하지 않게 해 cycle을 방지한다. 다른 모듈은 공개 contract로만 협력한다.
8. 공유 자원/Service와 요청 값/Tx-bound Store의 수명을 구분한다. Tx-bound capability는 실제 Tx 안에서 새로 바인딩하며 commit 뒤 재사용하지 않는다. [ADR-0001](0001-transaction-bound-capabilities.md)을 유지한다.
9. 객체 연결·자원 준비·실행 시작을 구분한다. 조립만으로 요청 실행/Worker 시작·migration·default authority를 활성화하지 않는다. 종료는 admission 중단·drain/join 후 자원을 닫는다.
10. 정책 확정과 코드 전환을 구분한다. 기존 root wiring은 후속 동작 보존 리팩터링에서 이전하고 공개 API·오류·Tx/ID/Guard·테스트를 회귀 검증한다. 빈 composition package를 먼저 만들지 않는다.

## 조립 단위와 공개 표면

```text
bootstrap
  → tradingrecord root: 공개 조립 API
      → internal/composition/*_admission.go: 위임·권위 확인과 HTTP 연결
      → account/, book/(ADR-0008 기능 package): Account·Book 생성 연결
      → importing/(ADR-0008 기능 package): Import 관련 연결
      → ownerread/(ADR-0008 기능 package): Account/Book 단건·목록 조회 연결
```

root의 Module 메서드는 root에 남기고 내부 함수에 위임한다. Go에서는 다른 package에 선언된 타입의 메서드를 정의할 수 없으므로 파일을 하위 폴더로 옮기는 것만으로 이전하지 않는다.
공개 Options는 root가 소유하고, 내부에는 필요한 값/함수만 전달한다. root 타입을 내부가 받게 하거나 private 타입을 공개 alias로 우회 노출하지 않는다.
불필요한 동일 DTO·interface·거대한 Deps 복제를 만들지 않고 기존 작은 capability/함수를 재사용한다.
root 공개 표면이 커지면 `account.go`, `book.go` 등으로 나눌 수 있다. 단일 거대 module.go·Use Case별 root 파일을 강제하지 않는다.

계층마다 Module/조립 package를 만들지 않는다. 모듈별 composition도 실제 이전/구현이 생길 때 만든다.
Workflow의 교차 Tx bridge는 기존 공개 module binding을 같은 scope로 연결한다. Workflow 업무 오케스트레이션은 application에 두며 새 Aggregate/엔진을 만들지 않는다.

## 대안과 선택 이유

| 대안 | 판단 |
|---|---|
| root에 기능별 wiring 계속 추가 | 작은 규모에는 단순하지만 공개 표면/상세 조립이 섞임. 기존 코드는 전환 전 한시 유지 |
| 별도 공개 `tradingrecord/wiring` package | 외부 조립 경로를 늘림. 현재는 root 공개 API 하나로 충분 |
| internal/composition + 얇은 root | 채택. 내부 구현 은닉·업무별 탐색과 명시적 호출을 유지. 얇은 위임 비용은 수용 |
| 현재 Fx/Dig 도입 | 보류. 지금 확인된 파일 구성 문제는 기존 명시적 DI로 해결 가능 |
| 현재 Google Wire 도입 | 보류. 코드 생성 단계·유지보수 주체 선택이 추가됨. 원본 프로젝트는 유지보수 종료/archived |

Fx 같은 도구는 여러 서비스의 공통 인프라/수명주기 반복, 조립 graph 검증·역할별 구성 유지 비용이 실제로 커질 때 별도 ADR로 검토한다.
도입하더라도 업무 로직과 DI 도구를 분리하고 public contract·Tx 수명·내부 은닉은 유지한다. package 파일 수 하나만으로 도입/분리를 결정하지 않는다.

## 공개 사례에서 참고한 범위

- [Uber Fx 모듈 규칙](https://uber-go.github.io/fx/modules.html): 얇은 조립 모듈·소유한 컴포넌트·업무 코드와 도구 분리.
- [Fx lifecycle](https://uber-go.github.io/fx/lifecycle.html): 객체 초기화와 실행/종료 수명을 구분.
- [Grafana 조립 코드](https://github.com/grafana/grafana/blob/main/pkg/server/wire_core.go): provider set과 서버/CLI/테스트별 구성 사례. 현재 프로젝트의 필수 도구라는 뜻은 아님.
- [Google Wire 상태](https://github.com/google/wire): 기존 사용 사례와 신규 도입의 유지보수 판단을 구분.
- [카카오 Varlog 시작 코드](https://github.com/kakao/varlog/blob/6a885fbf6f7fa0347b24b49eb91dd0ac54460f3b/cmd/varlogsn/varlogsn.go): 명시 생성/options·Serve/Close. 카카오 전사 표준의 증거는 아님.
- [뱅크샐러드 Go 컨벤션](https://blog.banksalad.com/tech/go-best-practice-in-banksalad/): 시각·난수 등 외부 함수 주입. 특정 DI 컨테이너의 전사 채택을 추정하지 않음.

`internal/composition`이라는 이름/배치는 이 프로젝트의 선택이며 기업 공통 표준이라고 주장하지 않는다.
정책 채택 자체는 framework 설치·runtime route·DB migration·wiring 이동/회귀 성공의 증거가 아니다. 실제 이전 결과는 위 후속 검증 기록에서 확인한다.
