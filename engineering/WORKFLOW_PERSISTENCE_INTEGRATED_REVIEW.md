# Workflow Port/SQL·통합 리뷰 기록

상태: **구현 전 문서/source 리뷰**, 2026-11-13.
Go `aa1199e97fd7d03ee97fa32017afe1163515d431`, Context `242777a5a4b5586105a909d0f0b9cd3722e9fdfa`, Core `3eb596eda23c94ec883ade2b34f694988d364b6a`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`, integration `171834cce4e42ed2fe6e3960d3849f8a37522c1c`, Web `9354dfe321ee8543c10e0914249f06d6643ca6db` 기준이다.
[Port/SQL 계약](../docs/design/workflow-persistence/README.md)·[통합 판정](../docs/design/workflow-decisions.md)을 후속 작업의 진입점으로 사용한다.

## 범위와 결과

Workflow Domain/WUC-01~12·Context ADR-079 WP01~04·삭제/재처리 저장·Import/Analysis/Ledger 공개 참여와 기존 Port를 대조했다.
WFP-P01~19를 다섯 문서로 작성하고 WT-T01~08에 기존 결정·기술 우선안·제품 미채택·증적 대기를 정리했다.
19개는 실제 소비 능력 분류이며 interface/table 생성 목록이 아니다. Workflow 자체 상태/engine·business code·DDL은 추가하지 않는다.

| 리뷰 ID | 확인/조치 | 연결 |
|---|---|---|
| WIR-R01 | 기존 재처리 Existing의 decision/Outbox 문구를 불변 ACK binding과 변하는 delivery 상태로 구분. 정리된 delivery row만으로 원 성공을 부정/승인하지 않음 | P17/19·WT-T06·WR-DRAFT-13·RACK-DRAFT-05~11 |
| WIR-R02 | 삭제 late effect가 old claim 저장 권한과 혼동되지 않도록 fresh control 경로·원 intent 증거 수용을 연결 | P07·WT-T03/07·DELETE-009/010/013·APC-A13 |
| WIR-R03 | 내부 Root Store와 공개 module capability·양 모듈 facts 조율을 구분. Record가 Analysis interface를 받거나 Workflow에 Aggregate를 반환하지 않음 | P02/04/11·WT-T05·ADR-0001 |
| WIR-R04 | WP02 commit 가능한 rejection과 진짜 rollback 오류·원 response-kind/current Run·WP03 새 retry를 Port outcome으로 연결 | P03/11/12·WT-T01·WR-DRAFT-03~09 |
| WIR-R05 | 삭제/ReprocessingRun rank를 한 상대 graph로 연결하고 같은 물리 carrier/암묵 잠금 검증을 별도 유지 | SQL 후보·WT-T05·AST-A10/APC-A06/A11 |
| WIR-R06 | ordinary Session/NormalizationRun 소속·child namespace·private stable ID/검증 receipt와 live lease의 의미를 유지 | P13~16·WT-T04·WR-DRAFT-10~12 |
| WIR-R07 | count/closure/workset·legacy NULL/default·원본/remediation unique·증거/retention을 SQL 제약과 application 검증으로 나눔 | P04~09·WT-T02/03/08·DCTRL/DELETE 기존 계획 |
| WIR-R08 | ACK/cleanup 실제 부재·수명·서비스 권위와 운영 gate를 기술 문서/CI 성공으로 닫지 않음 | P18/19·WT-T07/08·WF/WR-G05~08 |

WIR-R01/02는 기존 요약의 생략/경계 명확화다. R03~08은 이미 있는 조건의 통합 판정이며 실제 장애/정보 유출·deadlock을 재현했다는 뜻이 아니다.
WFP-R01~10은 고정 source 대조다. Core의 idempotency/claim/checkpoint·V14/V17·ordinary Session/FK와 목표의 차이를 기록했다.
SQL의 snapshot/constraint/queue/partial index 설명은 PostgreSQL 공식 문서로 확인하고 출처를 해당 문장에 연결했다.
새 canonical/semantic 수용 ID는 만들지 않았으며 기존 TR-ACC/WR/RACK·DCTRL·LUC/AND/AUC/AST/AWR/APC 계획을 연결했다.

## 선행 상태·전파

조사 시 [Go #58](https://github.com/refinvest-dev/trading-review-api/pull/58)의 병합·정확 PR head CI와
[main CI](https://github.com/refinvest-dev/trading-review-api/actions/runs/43366395232)의 성공을 확인했다.
여섯 local HEAD는 조회한 remote main과 같았고 [Core snapshot #131](https://github.com/refinvest-dev/core-api/pull/131)은
Context `242777a5a4b5586105a909d0f0b9cd3722e9fdfa` 전파용 open 상태였다. snapshot apply·최신 cross-repository sync/smoke·배포·DB 인계를 수행하지 않았다.
이번은 Go Markdown만 변경한다. Context active 계약/fixture·Core/Compute/Web/integration source·DB/environment는 변경하지 않는다.
기존 사용자 변경/untracked·환경 파일은 hash로 보존하고 credential/환경 값은 출력하지 않는다.

## 실제 검사·미실행

로컬에서 전체 Markdown 185개·상대 링크 1164개, 변경 문서 상대 링크 392개·anchor 7개·고정 source 경로 43개 검사를 통과했다.
fence/공백·허용 변경 범위와 사용자/환경 파일 20개 hash 보존 검사도 통과했다. source 존재 확인은 semantic 동작 검증이 아니다.
결과와 commit/PR/CI는 ignored `workflow-persistence-*.json`에 분리하고 실제 PR head CI를 확인한다.
로컬 helper는 제품 정본/장기 증적을 integration에 복제해 관리하는 체계가 아니며 커밋하지 않는다.

새 Go interface/Store/Use Case/API/Worker·migration·candidate SQL/DDL/EXPLAIN·전체 writer 경합/성능·
UNKNOWN/expiry 장애·private R2/A2/child/Finding 지원·authority/HTTP/JWT·Analytics actual absence·late write/backend·
consumer/Worker join·운영 ID/DB history/backup restore·단일 writer 인계·업무 E2E/semantic assertion은 미실행이다.
기존 technical/Tx CI 성공을 새 Workflow 업무 수용 성공으로 승계하지 않는다.

## 다음 작업

Workflow HTTP/DTO 후보와 WF-G01/07·WR-G01/07의 잔여 결정을 Context에서 구체화한다.
outputs·실패 Run/원 receipt·explicit retry/child·Core/Gateway/Worker authority의 정확 request/response/profile·consumer를 리뷰한다.
ADR-079/073/AP/LP·삭제 control 후보 채택과 명시한 업무 구현 범위 전환은 별도이며 이번 리뷰로 자동 승인되지 않는다.
