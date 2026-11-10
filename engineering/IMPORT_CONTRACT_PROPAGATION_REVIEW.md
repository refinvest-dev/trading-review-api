# Import 계약 전파·저장 설계 기준 확인

상태: **2026-11-10 관측 기록**. 현재 main·후보 검증과 Go 구현 전 설계를 구분한다.
계약/제품 정본은 Context다. 이 문서는 실행/리뷰 증적이며 Go 업무 HTTP/Worker·실제 DB 인계 완료가 아니다.

최신 반영 상태는 [main 반영 후 재검증](#main-반영-후-재검증-완료)을 따른다. 아래 후보/미병합 표기는 이전 관측 이력이다.

## 반영된 선행 변경

| 변경 | merge 기준 | 확인 |
|---|---|---|
| [Core #127](https://github.com/refinvest-dev/core-api/pull/127) | `c5dc6dec95eadc02f6e407b0e70fcee2c583c336` | 이전 Context 문서 snapshot |
| [integration #58](https://github.com/refinvest-dev/integration/pull/58) | `ec40a12614a5a9f35cffaa57280c6512b93f371a` | Import draft 정확한 파일명 분류·실제 PS optional gate |
| [Context #59](https://github.com/refinvest-dev/context/pull/59) | `7c7d6fbee0334e599bd72189a2f65c492e4064f3` | 내부 Import HTTP DRAFT·문서/checker |
| [Go #38](https://github.com/refinvest-dev/trading-review-api/pull/38) | `5980d6b86d069c6887a0765158f64295693b47d4` | Go 계층/DTO·미채택 gate 연결 |

이전 PR의 default CI 실패는 Core 문서 snapshot 지연, Context preview 실패는 integration main의
미분류 `openapi/drafts/trading-review-import.yaml`이 원인이었다. 해당 실패를 성공으로 덮어쓰지 않고,
선행 snapshot/분류 반영 후의 재실행·후보 artifact를 확인했다.

## 실행 증거와 범위

| 실행 | 결과·검증 범위 |
|---|---|
| [Context #59 preview 재실행](https://github.com/refinvest-dev/context/actions/runs/42775491910) | success. 새 draft 분류 오류 복구 |
| [integration #58 Contract sync](https://github.com/refinvest-dev/integration/actions/runs/42772681639)·[API smoke](https://github.com/refinvest-dev/integration/actions/runs/42772681760) 재실행 | success. 초기 실패와 별도 attempt |
| [Context main draft checks](https://github.com/refinvest-dev/context/actions/runs/42782591950)·[impact](https://github.com/refinvest-dev/context/actions/runs/42782591835) | success. `7c7d6fbee0334e599bd72189a2f65c492e4064f3` |
| [Go main CI](https://github.com/refinvest-dev/trading-review-api/actions/runs/42782601903) | success. `5980d6b86d069c6887a0765158f64295693b47d4`, 후속 저장 문서 branch 검증과 별도 |
| [integration main Contract sync](https://github.com/refinvest-dev/integration/actions/runs/42782333555)·[API smoke](https://github.com/refinvest-dev/integration/actions/runs/42782333696) | success. 아래 **이전 Context/main tuple**의 두 compatibility artifact 확인 |
| [최신 Context 전파 candidate 검증](https://github.com/refinvest-dev/integration/actions/runs/42782611994) | candidate-sync·candidate-smoke success. 아래 **최신 Context/Core 후보 tuple**의 두 compatibility artifact 확인 |
| [완료 collector](https://github.com/refinvest-dev/integration/actions/runs/42783802322) | `contract-candidate-evidence.json` outcome success, 두 check success·오류 없음·다섯 checkout SHA 일치 |
| [Core #128 CI](https://github.com/refinvest-dev/core-api/actions/runs/42782656502) | success. Core candidate `6179c6b7e7c94b88752a5b4284f2292a24563e96` |

### artifact의 실제 checkout

| 저장소 | 이전 Context/main tuple | 최신 Context/Core 후보 tuple |
|---|---|---|
| Context | `47c9af8de76ba97f1ff35f40c046da3de0ba6bfb` | `7c7d6fbee0334e599bd72189a2f65c492e4064f3` |
| Core | `c5dc6dec95eadc02f6e407b0e70fcee2c583c336` | `6179c6b7e7c94b88752a5b4284f2292a24563e96` |
| Compute | `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` | 동일 |
| Web | `9354dfe321ee8543c10e0914249f06d6643ca6db` | 동일 |
| integration | `ec40a12614a5a9f35cffaa57280c6512b93f371a` | 동일 |

각 sync/smoke artifact의 verification/validation outcome은 success이고 다섯 repository가 available/clean이다.
main 실행 이름만 보고 최신 Context까지 반영됐다고 하지 않는다. propagation 최초 manifest의 outcome pending은
접수 시점 값이며, 완료 판정은 collector의 최종 JSON과 두 job/artifact를 확인했다.
기존 Core/Compute/Web smoke success를 새 Go Import endpoint의 E2E success로 확대하지 않는다.

## Core #128 snapshot 리뷰와 남은 main 반영

[Core #128](https://github.com/refinvest-dev/core-api/pull/128)은 관측 시 **미병합**이다.
PR head의 다음 다섯 경로만 변경됐고, 문서/spec 네 파일은 Context `7c7d6fbee0334e599bd72189a2f65c492e4064f3`와 각각 일치한다.
marker도 동일 Context SHA다. Core local main을 후보로 바꾸거나 snapshot을 수동 편집하지 않았다.

```text
docs/DECISIONS.md
docs/TRADING_REVIEW_IMPORT_CONTRACT_DRAFT.md
docs/TRADING_REVIEW_IMPORT_HTTP_DRAFT.md
openapi/drafts/trading-review-import.yaml
openapi/CONTEXT_REVISION
```

후속 순서: 사람이 snapshot PR을 리뷰/merge → 실제 Core main 반영 SHA 확인 → Context/Core/Compute/Web/integration
main SHA를 고정한 sync/smoke·clean artifact 확인이다. 사람 merge 규칙은
[Core Git 규칙](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/docs/GIT_WORKFLOW.md)을 따른다.
candidate CI success는 현재 Core main snapshot 동기화 완료나 이 PR의 자동 merge 근거가 아니다.

## 저장 설계로 이어갈 기준

Core business/source는 `c5dc6dec95eadc02f6e407b0e70fcee2c583c336`, Go 기준은 `5980d6b86d069c6887a0765158f64295693b47d4`다. Core #128은 snapshot 변경이며
업무 Store/Worker 구현을 바꾸지 않는다. source 코드/SQL과 채택 정본을 대조해 소비자별 Reader/Store·일반 Update와
Admission/Publication·Tx/lock·Object adoption/UNKNOWN·Stage/ACK·ID/legacy 인계를 상세화한다.

이번 관측에서 실제 사용자 DB 조사/DDL·migration/backfill·운영 cutover·새 Go 업무 코드는 수행하지 않았다.
ADR-074/075/076은 여전히 미채택 DRAFT이며 authority Import profile/쓰기 차단 선형화·public mapping·
전체 writer/lock/count/closure·실제 target/history 수용은 별도다. 문서 merge나 static/CI 성공으로 채택하지 않는다.

## main 반영 후 재검증 완료

2026-11-10 후속 관측에서 [Core #128](https://github.com/refinvest-dev/core-api/pull/128)은
`d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1`, [Go #39](https://github.com/refinvest-dev/trading-review-api/pull/39)는
`9e27749007466509b6d07959b8040bfe30f0bf1c`로 merge됐다. 현재 로컬도 해당 origin/main과 일치하며 후보 checkout으로 대체하지 않았다.

| 저장소 | 실제 main 고정 SHA |
|---|---|
| context | `7c7d6fbee0334e599bd72189a2f65c492e4064f3` |
| core | `d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1` |
| compute | `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` |
| web | `9354dfe321ee8543c10e0914249f06d6643ca6db` |
| integration | `ec40a12614a5a9f35cffaa57280c6512b93f371a` |

다섯 main SHA를 inputs로 고정해 integration main의 workflow_dispatch를 새로 실행했다.

- [Contract sync](https://github.com/refinvest-dev/integration/actions/runs/42791663289): success. compatibility artifact의 verification/validation success·실제 다섯 SHA 일치·available/clean 확인.
- [API smoke](https://github.com/refinvest-dev/integration/actions/runs/42791667177): success. compatibility artifact의 verification/validation success·실제 다섯 SHA 일치·available/clean 확인.

[Core main CI](https://github.com/refinvest-dev/core-api/actions/runs/42790769908)도 success다. 로컬 실행은
`powershell -NoProfile -ExecutionPolicy Bypass -File scripts/verify-contract-sync.ps1 -IncludeWeb`와 Core의
`powershell -NoProfile -ExecutionPolicy Bypass -File scripts/verify-context-doc-sync.ps1 -ContextPath <context checkout>`를 통과했다.
후자는 현재 Windows PowerShell에서 기본 경로 평가 오류가 있어 ContextPath를 명시한 실제 성공 결과다.
문서 snapshot 39개를 확인했으며 기본 경로 문제를 수정하거나 실패를 성공으로 표시하지 않았다.

따라서 이전의 Core snapshot 선행 조건은 이 SHA 조합에서 해소됐다. Context 초안 채택·authority 쓰기·실제 Go 업무 HTTP/Worker·
운영 데이터 인계는 별개다. Worker 실행 검토는 후속 설계이며
이 main smoke를 새 Go Worker E2E로 해석하지 않는다.
