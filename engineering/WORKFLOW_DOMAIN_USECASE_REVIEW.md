# Workflow 삭제·복합 재처리 Domain/Use Case 리뷰

상태: **구현 전 문서/source 리뷰**, 2026-11-12. 제품 후보 채택·업무 구현 전환·새 SQL/운영 수용 완료가 아니다.
[Workflow 상세 설계](../docs/design/workflow/README.md)가 후속 작업 진입점이다.

## 재개 시 확인한 실제 상태

| 저장소 | local HEAD = 조사 시 remote main | 보존 상태 |
|---|---|---|
| Go | 8067fbf4bfd2fa2cbda96371c330dd0350820e83 | clean main에서 이번 작업 브랜치 분기 |
| Context | d6eb79cb7b4308b21e2787c3387955476f29a78c | PR_BODY.md·PR_RESULT_DELIVERY.md·PR_RESULT_INTEGRITY.md untracked 보존 |
| Core | 3eb596eda23c94ec883ade2b34f694988d364b6a | clean main, 읽기만 수행 |
| Compute | 113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963 | 수정된 PR_BODY.md 보존 |
| Web | 9354dfe321ee8543c10e0914249f06d6643ca6db | 수정된 AGENTS.md 보존 |
| integration | 171834cce4e42ed2fe6e3960d3849f8a37522c1c | PORTFOLIO_DURABLE_DISPATCH.md·scripts/__pycache__/ untracked 보존 |

현재 GitHub 계정의 여섯 저장소 pull/push 권한을 API로 확인했다. 계정 변경에 따른 sandbox Git ownership 검사와
gh PATH 부재는 환경 승인 후 Git·credential helper/API로 확인했으며 global safe.directory/인증 설정은 변경하지 않았다.
credential 값·.env 내용은 출력하지 않았다. 각 저장소 AGENTS와 적용 Git 규칙을 읽고 Go 문서만 변경한다.

[Go #54](https://github.com/refinvest-dev/trading-review-api/pull/54)는 `2026-11-11T17:20:47Z`에 병합됐고
merge SHA는 위 Go main이다. head `de88ef71342071c52f250e030203547d834722dc`의 두 커밋과
[Go CI 성공](https://github.com/refinvest-dev/trading-review-api/actions/runs/43066887969/job/130684120234)을 다시 확인했다.
#53/54의 Analysis 설계를 반복 작성하거나 기존 CI를 Workflow 업무 수용으로 승계하지 않는다.

## 이번 상세화

| 문서 | 추가한 검토 경계 |
|---|---|
| [Domain/소유권](../docs/design/workflow/domain-and-ownership.md) | Record의 두 Aggregate·Analysis checkpoint·New/Restore/전이·일반 Update와 전용 원자 저장 |
| [삭제](../docs/design/workflow/deletion.md) | scope별 Guard/세대·request-time count/closure/checklist·actual absence·Root 이후 control·overlap/remediation |
| [재처리](../docs/design/workflow/reprocessing.md) | 5종 type·private source/R2/A2·최종 원자 묶음·실패/취소/UNKNOWN·ACK/제한 수명 |
| [WUC-01~12](../docs/design/workflow/usecases.md) | C/Q/Result·참여 capability·Tx owner·오류/시간·현재 public 매핑/내부 wire 공백 |
| [리뷰/수용](../docs/design/workflow/review-and-acceptance.md) | WFR-R01~12 source 차이·기존 canonical/기술 계획·WF-G01~08 |

독립 Workflow Aggregate/진행 테이블/engine을 추가하지 않는다. Core 중단·동일 PostgreSQL TR만 인계·Python 계산·
Record 권위·Tx-bound 참여·작은 consumer interface/함수 주입·Reader/Store·API DTO 분리·Snowflake/legacy 보존을 유지한다.

추가로 명시한 공백은 optional child 출력의 wire 표현·logical ownerId/ownerScope projection·durable failed Run과
즉시 HTTP 거절·기존 Session을 재개하지 않는 child binding·private/public FK·Ledger-only/latest 경합이다.
새 정책을 Go에서 고르지 않고 WF-G01~04로 남긴다. Analytics 실제 부재는 Normalization 삭제 계약을 복사하지 않는다.
ADR-073/private 수명·AP01~06/ADR-078·삭제 control DRAFT는 계속 미채택이다.

## 실제 검사와 미실행

상세 문서 최초 검사에서 전체 Markdown 162개·상대 링크 1002개, 신규 문서의 상대 링크
42개·anchor 1개·고정 source commit/path 24개와 fence/공백·문서 7개 범위 검사를 통과했다.
기존 사용자 수정/untracked와 환경 파일을 변경 대상으로 넣지 않았다. 고정 source 경로 확인은 semantic 실행 증거가 아니다.
진입점 연결 후 최종 검사는 전체 Markdown 162개·상대 링크 1013개, 변경 문서 상대 링크 283개·anchor 9개·고정 source 29개를 통과했다.
변경은 Markdown 13개로 한정했고 다른 다섯 저장소의 branch/status가 조사 때와 같음을 재확인했다.
원격 CI는 이 PR의 정확 head/run으로 별도 확인하며 기존 build/vet/race/PostgreSQL 검사는 기존 기술/실험 범위다.

canonical TR-ACC 및 기존 T02/T03·DCTRL·LUC/AND/AUC/AST/AWR/APC·RACK-DRAFT 계획을 연결했으며
이번에 새 semantic 테스트 목록을 복제하거나 실행하지 않았다. 실제 Go Workflow SQL/DDL/EXPLAIN·전체 lock graph·
DB/Storage/Compute HTTP·UNKNOWN/동시성/expiry 장애·부하·Worker join·Analytics remote absence·운영 authority/history·
Core writer 인계/복구·새 E2E는 미실행이다. E2E를 실행하지 않았으므로 최신 계약 sync/smoke 성공을 주장하지 않는다.
Go business source·migration·Context/OpenAPI·Core/Compute/Web source·DB/환경 파일은 변경하지 않는다.

## 다음 조건

WF-G01/02/05/06/07의 Context 후보/Compute 계약 연결과 Workflow 저장/Tx·실행 단계·Port/SQL을 상세 검토한다.
WF-G03/04의 private identity/FK·모든 writer graph·carrier/closure를 물리 모델과 연결하고 기존 수용 계획에 실제 증거를 붙인다.
그 뒤 명시한 범위의 구현 전환·WF-G08 운영/인계를 별도로 판단한다. 이 문서 완료로 Store/HTTP/Worker·migration을 시작하지 않는다.
