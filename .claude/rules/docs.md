---
paths:
  - "**/*.md"
---

# 문서를 다룰 때

- 상태 표기: 문서 예제·정적 schema·격리 기술 실험·실제 업무/운영 수용을 구분한다(`docs/architecture/26-test-reference-docs.md` "문서 상태와 우선순위").
- 제품 정책·공개 계약 변경은 `../../context`에서 먼저 한다. Go는 미채택 후보를 독자 활성화하지 않는다.
- 진행 변화는 `engineering/IMPLEMENTATION_STATUS.md`·`engineering/DESIGN_READINESS.md`·`docs/design/README.md`의 해당 항목과 실제 증거에 반영한다.
- `AGENTS.md`에 단계별 진행 문단을 누적하지 않는다. Codex의 기본 `project_doc_max_bytes`(32 KiB)를 넘으면 지시가 잘린다.
- 편집 후 `python -B scripts/check-doc-links.py --changed`로 링크·anchor를 검사한다.
