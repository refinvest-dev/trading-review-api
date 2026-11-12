# Workflow 계약 후보 연결 리뷰

상태: **문서/source 리뷰**, 2026-11-12. [후보 연결](../docs/design/workflow-contract-review.md)이 진입점이다.
WP01~04/ADR-079는 미채택이며 WF-G01/02·나머지 gate를 닫지 않는다.

## 기준과 범위

Go #55는 2026-11-12T02:42:02Z 병합됐고 local/remote main은
`e00d0991abc72a9ebc446411d00cd4679b0671b8`로 일치했다.
head `176f1b2e700439acaccf4d808f08aa32fe1217a0`의
[기존 Go CI 성공](https://github.com/refinvest-dev/trading-review-api/actions/runs/43142611559/job/130932915411)을 확인했다.
이전 #54 Analysis와 #55 Workflow Domain/Use Case를 반복 작성하지 않고 후보 연결만 추가한다.

Context 기준 main은 `d6eb79cb7b4308b21e2787c3387955476f29a78c`, 이번 후보는
[Context PR](https://github.com/refinvest-dev/context/pull/64)·`c5e0ba6ac3a8b1c6c0eed204a009383cc3fe8c3b`다. Go 설계가 미병합 Context 후보를 고정 참조하는 의존을 명시한다.
제품 의미는 Context에 두고 Go에는 WUC/모듈·저장 책임 및 잔여 gate를 연결한다.
Core/Compute/Web/integration의 HEAD와 사용자 수정·untracked는 재개 시 기록 상태를 보존한다.
현재 계정의 여섯 저장소 pull/push 접근을 확인했고 환경 승인으로 sibling Git/쓰기를 수행했다.
인증/환경 값을 출력하거나 global safe.directory를 바꾸지 않았다.

## 정합화한 경계

- 현재 API의 raw 부재 410·즉시 registry 422와 canonical failed Run Then을 함께 다루는 WP02 후보를 연결했다.
  단순 preflight 거절이나 일괄 202를 Go에서 채택하지 않는다. 원 receipt와 현재 Run 상태도 구분한다.
- 명시 outputs·원 hash/full binding·explicit retry parent와 child identity를 WP01/03/04에 연결했다.
  ordinary Import active-session 제약은 Core 소유이며 accepted Session을 재개하지 않는다.
- canonical/terms rebuild·Finding-only·private source의 Compute 지원을 별도 조건으로 남겼다.
  Ledger-only latest·private 물리 모델·수명/ACK·Analytics 실제 부재·control/운영 인계는 계속 미해결이다.

## 검사와 미실행

변경 Markdown의 상대 링크·anchor·고정 source commit/path·fence·공백·허용 경로와 보호 파일 15개 내용을 검사했다.
Context는 기존 Markdown 회귀 3개·Analytics 정적 계약/299 local links와 읽기 전용 impact plan을 통과했다.
impact plan은 Core doc snapshot 후속 변경을 제시하며 이번 작업에서는 apply/publish하지 않았다.
Go PR의 정확 head CI 결과는 별도로 확인하며 기존 technical/runtime·Tx 실험 범위로만 해석한다.

14개 Context semantic assertion·실제 Workflow SQL/DDL/EXPLAIN·전체 lock graph/UNKNOWN/동시성/expiry·
private R2/A2·새 Compute surface·Analytics absence·HTTP/JWT/authority·Worker/부하·운영 인계/restore·E2E는 미실행이다.
업무 코드/active OpenAPI/vector·DB/환경은 변경하지 않았다. E2E를 실행하지 않아 최신 sync/smoke 성공을 주장하지 않는다.

다음은 저장/Tx·실행 단계·소비자 Port 상세 검토와 WP별 제품/consumer 리뷰다. 문서 merge/CI 성공은
ADR-073/AP 후보 채택·Workflow 업무 구현·실제 Go 인계 완료가 아니다.
