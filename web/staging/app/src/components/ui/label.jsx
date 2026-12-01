import * as React from "react"
import { cn } from "@/lib/utils"
import { Root as LabelPrimitiveRoot } from "@radix-ui/react-label";


const Label = React.forwardRef(function Label({
  className,
  ...props
}, ref) {
  return (
    <LabelPrimitiveRoot
      ref={ref}
      data-slot="label"
      className={cn(
        "flex items-center gap-2 text-sm leading-none font-medium select-none group-data-[disabled=true]:pointer-events-none group-data-[disabled=true]:opacity-50 peer-disabled:cursor-not-allowed peer-disabled:opacity-50",
        className
      )}
      {...props}
    />
  )
});

export { Label }
