# Validate 접수 Use Case·Store 검증

[ADR-099 접수 설계](../docs/design/import-validate-admission.md)의 구현 순서 2다. 접수 Use Case와 접수 전용 PostgreSQL Store, 그리고
Runner 조립까지 격리 구현했다. route·위임 ingress·Main 선택·Normalization Worker·결과 발행·Retry·Core 중계는 없다.
`importing.NewValidator`는 호출자가 직접 주입하는 trusted composition 진입점이며 어디에도 연결하지 않았다.

## 구현한 것

| 계층 | 내용 |
|---|---|
| `contract/importvalidate` | `Command`(owner·Member revision·Session·key·canonical target)와 오류 값. 결과는 `importsession.SessionView`다 |
| Port | `importing/internal/port.ImportValidationStore`. Create/Upload Store를 넓히지 않은 접수 전용 Store다 |
| Use Case | `importing/internal/application.Validator`. 입력 검증 → 부모 hint → 잠금 → key claim → replay/상태/target → pin·catalog → Artifact → `NewAdmission` → 저장 → mapping 완료 → view |
| Store | 잠금(Account control→Account→Book→Session→Artifact), claim, Run·Attempt·Dispatch·audit Insert, 조건부 Session Update, active Run 확인, 저장 pin·terms 재읽기 |
| 접수 전 잠금 | `RequireOpenTransition`(공유 advisory lock 28028 뒤 `paused` 확인)과 `LockValidateMember`. 둘 다 같은 Tx의 첫 문장들이다 |
| 저장 pin | `importpins.DecodeStoredTerms`가 terms 바이트의 크기·digest·binding을 검증하고 `instruments`를 canonical로 돌려준다 |
| catalog | `importpins.Provider.Supports`가 정확한 저장 pin(profile·origin·policy·version 문서)만 지원으로 답한다 |
| 조립 | `importing.NewValidator`. `ErrCommitUnknown`→`ErrOutcomeUnknown`, rollback 정리 실패→`ErrUnavailable` |

## 설계에서 확정한 점

- replay(같은 key·같은 fingerprint)는 Session의 현재 view만 읽는다. pin·catalog·raw 만료는 다시 보지 않는다. 같은 key의 다른 fingerprint는 409다.
- 새 key가 이미 `VALIDATING`인 Session에 오면 active Run이 같은 owner·Book·Session의 활성 상태일 때만 mapping을 만들고 view를 돌려준다. 두 번째 Run은 만들지 않는다.
- 시계는 모든 잠금 뒤에 한 번만 읽는다. 값이 Session의 `updated_at`보다 이르면 저장하지 않고 503이다.
- claim 이후의 모든 거절은 Tx rollback으로 claim도 함께 사라진다. 거절한 요청이 key를 소비하지 않는다.
- 저장 pin은 현재 설정이 아니라 Session row·origin·archive 바이트로 다시 읽는다. 읽은 version 문서가 Session row와 다르면 500이다.
- 전환 gate가 paused면 replay도 503이다. 클라이언트는 같은 key로 다시 호출한다.

## 실행 결과

| 검사 | 결과 |
|---|---|
| `importing/internal/application` Use Case 단위 테스트(fake Store) | 통과 |
| `importpins` `DecodeStoredTerms`·`Provider.Supports` 단위 테스트 | 통과 |
| `go build ./...`, `go vet` | 통과 |
| PostgreSQL 통합 테스트(`tests/integration/importcreate/import_validate_test.go`) | 로컬은 `TRADING_REVIEW_TEST_DATABASE_URL`이 없어 컴파일·vet만 했다. **CI 통과(Linux, `-race`, 필수 PostgreSQL)**: PR #233의 병합 CI. 한 번은 Member 철회 대기의 기대값(`ErrAuthorityDenied`)이 틀려 실패했고 고친 뒤 통과했다. 이 CI는 Core의 실제 migration으로 만든 DB가 아니다 |

단위 테스트가 고정하는 것: 처리 순서와 호출 순서, replay가 pin·catalog·Artifact·Insert를 호출하지 않음, 같은 key·다른 target 충돌,
target 일치/불일치/무pin, 상태 분기(`VALIDATING` 합류·active 아님·종료 상태), Session·Book 불일치, catalog 미지원, Artifact 부재·중복·삭제·만료(경계 포함)·dialect·저장값 이상,
시계 역전, 각 Store 단계의 오류 비은폐, 잘못된 command와 취소된 context.

PostgreSQL 통합 테스트가 확인하는 것(위 CI에서 통과): 한 Tx 안의 Run·Attempt·Dispatch·audit·Session 전이와 mapping, replay의 Run 불변,
거절 시 claim rollback, 전환 pause의 replay 포함 거절, Member 잠금 대기와 revision 변경, 삭제 pending·부재 Session.
fixture의 Run 표는 Core의 Flyway 표 중 Go가 쓰는 열만 옮긴 것이며 Core의 실제 migration으로 만든 DB가 아니다.

## Raw-only 삭제와의 commit 순서

코드를 읽어 확인한 점(실행하지 않았다):

- 두 쓰기 경로는 Account control → Account → Book → Session `FOR UPDATE` 순서가 같다. 삭제는 그 뒤에 Artifact와 Run을 잠그고
  접수는 Artifact를 잠근 뒤 Run을 넣는다. 둘 다 Session 행을 먼저 잠그므로 동시에 진행되지 않고 한쪽이 먼저 commit된 상태를 다른 쪽이 본다.
- 접수가 먼저면 Session의 `active_normalization_run_id`가 채워져 있고 Run의 `input_json.artifacts[].artifactId`가 JSON 숫자라서
  삭제의 `artifactMembership`이 영향 Run으로 분류한다. unresolved legacy로 빠지지 않는다.
- 삭제가 먼저면 artifact가 `DELETION_PENDING`이라 접수가 `ACTIVE`가 아닌 슬롯으로 거절한다(`410 SOURCE_ARTIFACT_DELETED`, ADR-099).

이 두 순서를 같은 DB에서 이어서 실행하는 테스트는 `tests/integration/importcreate/import_validate_raw_delete_test.go`다.
접수 쪽 fixture에 삭제 쪽 task 표를 더했고, Run·attempt·Dispatch 표는 접수 fixture의 것을 그대로 쓴다. 삭제 fixture의 축약된 Run 표를
쓰지 않았다. 이 파일은 PR #235의 CI에서 실행되어 **통과했다**(Linux, `-race`, 필수 PostgreSQL이라 skip되지 않는다). 위 코드 읽기의 세 점과 같은 결과다. 이 CI는 Core의 실제 migration으로 만든 DB가 아니며, 접수 fixture의 Core 모양 표에 삭제 task 표를 더한 것이다.

## 남은 일

- Core의 실제 schema(Flyway migration으로 만든 DB)에서의 확인
- Core의 Run 복원 규칙이 저장 row를 읽는지
- Auth의 Validate용 Member 잠금 함수(후보 이름 `lock_trading_import_validate_member`만 fixture에 있다)
- RetryPolicy·전달 정책의 배포 설정 key, grant 갱신 기한 해석의 context 확인
- 구현 순서 3: 내부 HTTP·위임·명시 Main 선택(기본 off), 그리고 `Provider.Supports`를 root 옵션의 `Supports`에 연결하는 조립
- Normalization Worker·결과 발행·Retry·Core 중계
