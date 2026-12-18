package com.keben.app.core.models

object CaseTriageClassifier {
    fun classifyLane(
        category: CaseCategory,
        isWitness: Boolean,
        imminentDanger: Boolean,
        repeated: Boolean,
        sleepOrSchoolFear: Boolean,
        saveOnly: Boolean,
        hasSensitiveUnder18Attachment: Boolean = false,
    ): CaseLane {
        if (
            imminentDanger ||
            category == CaseCategory.SELF_HARM ||
            category == CaseCategory.SENSITIVE_MEDIA ||
            hasSensitiveUnder18Attachment
        ) {
            return CaseLane.RED
        }
        if (category == CaseCategory.PHYSICAL_ASSAULT || (repeated && sleepOrSchoolFear)) {
            return CaseLane.ORANGE
        }
        if (saveOnly) {
            return CaseLane.GREEN
        }
        if (
            repeated ||
            sleepOrSchoolFear ||
            isWitness ||
            category == CaseCategory.CYBERBULLYING ||
            category == CaseCategory.ISOLATION ||
            category == CaseCategory.WITNESS
        ) {
            return CaseLane.YELLOW
        }
        return CaseLane.GREEN
    }
}
