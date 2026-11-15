# Workflow receipt 저장·Tx 설계 검토 기록

작성일: 2026-11-15. Go 기준 `7bcabc08cce9f772398deca69ed504a6269d3a12`, Context 기준 `0f089d1a317466e8df635e6a48eb5b0ff7d593d6`.
범위는 [receipt 저장 설계](../docs/design/workflow-receipt-storage/README.md)와 기존 WFP/삭제 graph의 문서 연결이다.
Context 정본/기간/No-Run schema·hash/vector·업무 코드·SQL/DDL·환경 파일은 수정하지 않는다.

## 결과와 근거

ADR-080/081은 이미 명시 채택됐다. 정책 재논의 없이 최소 원장/진단/차단의 Record 소유권·작은 소비 능력을 상세화했다.
namespace header 유지·원 payload 분리·slot incarnation·별도 claim/anchor revision은 구현 전 기술 우선안이다. 세 Aggregate/table·BaseReceipt를 만들지 않는다.
기존 WFP의 ‘새 public command만 namespace fence’가 예약 전환/해제 writer를 설명하지 못하는 점을 보완했다.
삭제 Worker가 parent/control 잠금 뒤 key를 추가로 잡는 역순을 피하고 queue/plan commit 뒤 fresh key-first Tx를 사용한다.
삭제 commit 직후 아직 live 표현인 예약의 원 control 확인·cross-Book 재사용 차단·동일 예약에서 payload 제거/checkpoint 원자 전환을 정의했다.
30일/180일은 현재 잠금 뒤 clock과 원 decision/현재 control anchor에 결속한다. UNKNOWN/ABA·복구 anchor 변화와 실제 부재를 분리했다.

## 선행 반영 재확인

- [Context #75](https://github.com/refinvest-dev/context/pull/75)·[Go #70](https://github.com/refinvest-dev/trading-review-api/pull/70) 병합을 GitHub API로 재확인했다.
- [Core snapshot #139](https://github.com/refinvest-dev/core-api/pull/139)는 병합됐다. head `a8d68fd8acafd85e006e7a60feb3c566d4c2c9bd`의 Module boundaries and PostgreSQL regression 성공을 확인했다.
- Core `c450aeb331bdc90d5cb1cdca5a2638012a1f7d91`에서 Context 위 기준에 대한 `verify-context-doc-sync.ps1`을 실행해 문서63개 동기화 성공을 확인했다. 직접 snapshot apply/merge는 하지 않았다.

위 증거는 해당 head/문서 snapshot에 대한 것이다. main 배포·Workflow 실제 업무 수용·새 E2E 성공을 뜻하지 않는다.

## 문서 검증과 미실행

변경 Markdown의 상대 링크/anchor·고정 source SHA/path·fence·공백·허용 변경 범위와 전체 Go Markdown 상대 링크를 검사한다.
최종 실행 집계는 PR에 기록하며 사용자 수정/untracked/환경 파일20개의 초기 hash와 타 저장소 HEAD/status를 비교한다.
Context/OpenAPI/checker가 바뀌지 않으므로 이전 정적 검사 수치를 새 실행 결과로 재사용하지 않고 무변경 checker도 재실행하지 않는다.

새 SQL/DDL/EXPLAIN·cleanup TTL·전체 writer 잠금/경합·ABA/UNKNOWN/lease/expiry 장애·보호 key 회전·backup restore·actual absence·HTTP/JWT·E2E는 실행하지 않았다.
기존 Go CI의 runtime/Tx 기술 검사는 이번 receipt 업무 assertion의 구현/성공 증거가 아니다.
[수용 연결](../docs/design/workflow-receipt-storage/review-and-acceptance.md)에 기존 WUC/WFP/WR/WF/TR-ACC별 미실행 계획과 물리/보안/운영 gate를 기록했다.
업무 구현·운영 활성화는 별도 범위다. 다음은 최소 descriptor/보안 key 표현·물리 제약/잠금 graph의 구체 검토다.
