# GIT_WORKFLOW.md — Trading Review Go Git 규칙

이 문서는 이 저장소의 사람이 수행하는 작업과 코딩 에이전트 작업에 적용한다.
Core의 `docs/GIT_WORKFLOW.md`를 기준으로 작성했다. 이 파일은 Go 저장소 소유이며 context
snapshot이 아니다. 제품 도메인·계약 정본은 context에 둔다.

## 1. 작업 권한

| 작업 | 규칙 |
|---|---|
| 로컬 커밋 | 허용. 의미 있는 단위가 완료되면 검증 후 커밋 |
| 작업 브랜치 생성/전환 | 허용. main/develop을 작업 브랜치로 사용하지 않음 |
| 자신이 만든 작업 브랜치 push | 허용. 인증정보·대상·diff 확인 후 수행 |
| PR 생성 | 허용. 검증 결과와 관련 ADR/Use Case를 명시 |
| main 직접 push / PR merge | 에이전트 수행 금지, 사람이 PR 리뷰 후 반영 |
| force-push | 공유 브랜치 금지. 자기 브랜치도 사용자 사전 확인 |
| 브랜치 삭제 | 자기 작업 브랜치의 merge 후 정리 외에는 사람이 수행 |
| 보호 규칙·secret 등 원격 설정 변경 | 사람이 수행 |

사용자가 규칙을 먼저 검토하겠다고 요청한 경우 커밋·push 전에 해당 검토 단계를 따른다.
위 권한은 자동 수행 의무가 아니며 세션 범위와 파일시스템 권한을 따른다.

## 2. 브랜치

형식: `<type>/<work-scope>-<짧은-설명>`.
type은 Core와 동일하게 다음을 사용한다. scope와 설명은 소문자 kebab-case로 작성한다.

| 브랜치 type | 용도 |
|---|---|
| feature | 사용자 기능·업무 처리·새 실행 경로 추가 |
| fix | 버그·계약 위반·잘못된 동작 수정 |
| refactor | 동작을 유지하는 내부 구조 개선 |
| docs | 정본·설계·개발 안내 문서 변경 |
| chore | 도구·설정·의존성·CI·테스트 기반 등 유지관리 |

브랜치는 작업 전체의 주된 목적을 표현한다. feature 브랜치에도 feat/test/docs 커밋이 함께
들어갈 수 있다. 테스트만 추가하면 chore를 사용하고, 버그 수정에 딸린 테스트는 fix에 포함한다.
scope는 기능이나 작업 영역, 설명은 그 안에서 수행할 구체 작업을 나타낸다.
예를 들어 `feature/trading-import-admission`은 trading-import 영역의 admission 작업이다.
파일명·담당자명·날짜만으로 작업을 설명하지 않는다.

예: `docs/architecture-foundation`, `feature/trading-import-admission`, `fix/ack-outbox-retry`.

로컬 main에 커밋이 없는 초기 저장소도 먼저 작업 브랜치를 만들고 첫 커밋을 작성한다.
원격 default branch의 최초 생성이나 bootstrap 예외가 필요하면 사람이 결정한다.
초기 저장소라는 이유로 main 직접 push를 자동 허용하지 않는다.

### main/develop 운영 검토

현재 원격 기본 브랜치/보호 설정은 이 문서만으로 변경하지 않는다. 다음은 develop 도입 시의
제안이며 브랜치 생성·default branch 변경 전에 운영 방식을 확정한다.

- main: 검증된 릴리스 기준. 실제 배포 여부는 배포 기록·tag로 확인한다.
- develop: 다음 릴리스의 통합 기준. 검증 가능한 상태를 유지한다.
- 작업 브랜치: develop에서 분기하고 PR도 develop으로 보낸다. develop 직접 작업/push는 하지 않는다.
- 릴리스: 검증된 develop을 main으로 PR 반영한다. 상시 release 브랜치는 우선 도입하지 않는다.
- 운영 긴급 수정: main에서 fix 브랜치를 만들고 main 반영 뒤 같은 수정을 develop에도 즉시 통합한다.
- main/develop은 모두 PR·필수 검사·force-push 차단 대상으로 보호한다.

main/develop 간 반복 릴리스는 공통 이력을 보존하는 merge 방식을 사용한다. develop→main을
매번 squash해 이력을 분리하거나 main의 긴급 수정 commit을 누락하지 않는다.
feature PR의 squash/merge 선택은 커밋 의미 단위와 저장소 merge 정책에 맞춰 별도 확정한다.
환경별 배포와 branch 이름은 별개다. develop에 merge했다고 검증 실패 상태를 허용하지 않는다.

## 3. 커밋 메시지

Conventional Commits 형식:

```text
<type>(<scope>): <설명>

<선택 본문: 무엇을, 왜 변경했는지와 관련 ADR/Use Case>
```

제목은 변경 결과를 간결하게 설명한다. 한국어/영어 모두 허용하되 한 제목 안에서는 자연스럽게
통일한다. 브랜치의 feature와 커밋의 feat는 구분한다.
| 커밋 type | 용도 |
|---|---|
| feat | 새 기능·업무 능력 추가 |
| fix | 잘못된 동작·불변식·계약 위반 수정 |
| refactor | 외부 동작을 유지하는 구조 개선 |
| docs | 문서 변경 |
| test | 테스트 추가·수정, 제품 코드 변경 없음 |
| perf | 동작 의미를 유지하는 성능 개선 |
| build | 빌드 도구·컴파일·패키징·의존성 구성 |
| ci | CI workflow·자동 검증 설정 |
| chore | 위 항목에 속하지 않는 유지관리·개발 편의 설정 |
| revert | 기존 변경 되돌리기, 대상 커밋과 이유 명시 |

구현과 검증 테스트를 함께 넣는 커밋은 구현 목적에 따라 feat/fix 등을 사용한다.
기능 수정이 포함된 변경을 chore/refactor로 숨기지 않는다. 브랜치 type과 커밋 type은 같을 필요가 없다.
호환성을 깨는 변경은 `!` 또는 `BREAKING CHANGE:`와 함께 영향·이관 방법을 명시한다.
이 표기는 context의 계약 변경 절차를 대신하지 않는다.

### Scope

- 저장소 이름 대신 제품 도메인·기능·작업 범위를 쓴다.
- 실제 변경 목적을 설명하는 가장 좁은 소문자 kebab-case를 선택한다.
- 여러 계층을 함께 바꿔도 같은 기능이면 동일한 기능 scope를 사용한다.
- 독립된 목적은 커밋을 나누며 scope를 억지로 하나로 합치지 않는다.
- 금지 예: core, core-api, compute-api, web, refinvest, trading-review-api, go.
- 허용 예: git-workflow, architecture, trading-import, normalization-dispatch, analysis-publication,
  scope-guard, ack-outbox, database-transaction, contract-sync.

```text
docs(git-workflow): establish branch and commit conventions
docs(architecture): define module boundaries and Go design rules
feat(trading-import): persist normalization admission and dispatch
fix(ack-outbox): preserve acknowledgement identity across retries
```

### 설명과 본문

- 설명은 무엇이 추가·수정·보장되는지 동사 중심으로 쓴다.
- `update files`, `작업 완료`, `수정`처럼 diff를 봐야 목적을 알 수 있는 제목은 피한다.
- scope에 쓴 영역을 반복하기보다 구체적인 결과를 설명한다.
  예: `fix(ack-outbox): 재시도 시 ACK 식별자 유지`.
- 본문은 제목만으로 이유·영향이 충분하지 않을 때 작성한다. 관련 ADR/Use Case,
  호환성·이관 영향과 중요한 선택 이유를 기록하며 작업 일지는 넣지 않는다.

### 커밋 단위

PR당 한 커밋을 기본값으로 삼지 않는다. 각 커밋은 한 가지 목적과 검증 가능한 결과를 가져야 한다.
규칙 수립, 아키텍처 문서, 계약 snapshot, 도메인/port, persistence/migration, use case/adapter처럼
변경 이유와 의존 순서가 다른 작업은 의미 단위로 분리한다. 구현과 관련 테스트는 함께 둔다.
파일 종류·개수·줄 수만으로 기계적으로 나누지 않는다.

선행 커밋만 checkout해도 해당 시점의 문서 링크·빌드·관련 검증이 성립하도록 구성한다.
다음 커밋이 있어야 이해되거나 컴파일되는 상태를 만들지 않는다. 기존 사용자 변경·임시 파일·
credential·실행 산출물·local evidence를 섞지 않는다. 명시적 경로를 stage하고 staged diff를 검토한다.
서로 다른 저장소는 각각 커밋하고 관련 ADR/PR로 연결한다.

## 4. 검증과 PR

PR 본문은 `.github/pull_request_template.md`를 사용한다. 필수 항목은
`## Summary`, `## Changes`뿐이다. 모든 항목 제목은 영어 H2, 본문은 한국어로 작성하며 전문 용어·식별자는 원문을 유지한다.
Validation/Impact/Related Links/Migration Plan/Rollback/Evidence/Review Notes 등은 이번 변경의
검토·적용에 필요한 내용이 있을 때만 추가한다. 같은 설명을 반복하거나 해당 없음으로 채우지 않는다.
검증 결과를 기재할 때 실행·실패·미실행을 구분한다. 중요한 실패·검증 공백·호환성·선행 의존·복구 정보는 생략하지 않는다.
세부 기준은 AGENTS.md의 PR 본문 형식을 따른다.

커밋 전에 scope·제목·staged diff·민감정보·임시 산출물을 확인하고 diff 공백 검사를 수행한다.
문서 변경은 링크/코드 블록/정본 충돌을 확인한다. 코드가 생기면 format/vet/unit과 변경에 필요한
실제 PostgreSQL/아키텍처 검사를 실행한다. 미실행·실패는 명확히 기록한다.

PR 제목도 커밋 형식을 사용한다. 본문에는 문제·결과·핵심 변경을 적고 검증·관련 문서는
리뷰에 필요한 경우 해당 설명에 연결한다. Core/Go/Compute 계약 변경이면 관련 context와 상대 구현 PR을
연결한다. Go 포함 E2E는 integration 동기화 검사 후 실행한다.
커밋 목록과 전체 diff를 검토하고 실제 구축된 필수 CI가 통과한 후 사람이 merge한다.
현재 Go 제품 서버는 미구축이다. transaction-spike CI는 실제 run 결과를 확인하며,
이 검사의 성공을 서비스 E2E나 전체 아키텍처 검증 완료로 기록하지 않는다.

## 5. GitHub 강제 설정

문서 정책과 실제 저장소 설정을 구분한다. 아래는 사람이 확인·설정할 항목이며 이번 문서 작성으로
활성화되었다고 간주하지 않는다.

- main PR 필수, 최소 1명 승인.
- 실제 구축된 필수 status checks 통과.
- main force-push와 삭제 차단, 에이전트 계정의 bypass 제외.

원격 branch protection이나 인증 설정은 문서 작업의 일부로 임의 변경하지 않는다.
